# Direct MCP slice 6: thin relay, `maku setup` defaults to direct, docs, acceptance — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** One implementation of `start`, `wait`, `answer` and `cancel` remains, the broker's: `maku mcp` becomes a pass-through that adds only the tools that work on the developer's disk, `maku setup` registers the direct connection where it is proven, the docs say so, and a runbook records the acceptance on the local k3d factory.

**Architecture:** `Relay.handle` forwards every message to `/mcp` unchanged, mirroring a 2026-07-28 message's `_meta` into the HTTP headers the transport requires, and serves `room_checkout`, `coordination_checkout` and `coordination_open` itself. The relay sends the client no request of its own any more (no `roots/list`, no `elicitation/create`), so its waiting table, its timeouts and its `tasks/result` poll go. An older broker's `unknown tool: start` is translated to one line, `broker_too_old`, in the style of today's `mcp_needs_roomctl` translation. `maku setup` gains a per-agent direct command beside the relay command and picks it when the broker reports the direct connection.

**Tech Stack:** Go 1.27 (stdlib `testing`, `httptest`), the hand-written wire in `internal/mcpwire`, the agents' own CLIs (`claude mcp add`, `opencode`), Hugo docs checked by `hack/docs.sh` and `hack/vocabulary.sh`, k3d for the acceptance.

**Spec:** `docs/superpowers/specs/2026-12-03-direct-mcp-connection-design.md`, sections "The relay (D12)", "Tool surface (D4, D5)", "Observability (D13)" (the old counter's removal) and "Testing and acceptance" (D14).

## Global Constraints

- Decisions D1–D14 of the spec are fixed. Do not reopen them.
- stdlib `testing` only: no testify, gomock or mockery; hand-written fakes; table-driven `t.Run` with behaviour names.
- TDD: the failing test first, then the least code that passes it. `-race` on every `go test`.
- Every new `.go` file starts with `// SPDX-License-Identifier: Apache-2.0`. Run `gofmt -w` on every Go file you touch.
- `forbidigo`: no `fmt.Print*`, no `log.*`, no `slog.Default()`, no `time.Sleep` outside tests, no `http.DefaultClient`.
- No secret on argv: a client ID is public and may be an argument; a token never is.
- Never `InsecureSkipVerify`, tests included.
- Lint through `task lint`, never a bare `golangci-lint run`. The `unused` linter is how Task 4 proves nothing dead is left.
- Goldens are rewritten only by their flag: `go test ./internal/maku -run TestSetupPrintGolden -update-golden`.
- Docs pass `task docs` and follow the site's style: no decision ids, no cluster names, no status tags, no "harness profile", "capability profile", "egress profile" or "trio".
- "Maku" is the product in prose; `maku` is the binary.
- Never run a command with `HOME=...` or `env -i`. To keep a tool's config away from the real one, redirect only that (`XDG_CONFIG_HOME=$(mktemp -d)`, `t.TempDir()`).
- Work in a git worktree branched from a freshly fetched `origin/main`; rebase before every push.
- Commits in English, conventional style, one concern each, with no `Co-Authored-By` and no "Generated with" line. A refactor and the feature it enables are two commits.
- `task check` must exit 0 at the end (Docker running for the store tests).

---

## Depends on (verify in Task 1, before any code)

Slices 1–5 are assumed merged. This plan was written before they were, from the code of 2026-12-03 and the plans of slices 1, 2, 3 and 5 beside this file; slice 4's plan did not exist yet, so its work is named by behaviour. Task 1 runs each check. **A failed check in rows B1–B6 stops the plan**: the missing behaviour is slice 4's, and deleting the relay's copy would lose it.

| # | Relied on | From | Check |
|---|---|---|---|
| B1 | The broker lists and serves `start`, `wait`, `answer`, `cancel` on `/mcp`, in the spec's fixed order | slice 4 | `grep -n 'mcpwire.Start\|mcpwire.Wait\|mcpwire.Answer\|mcpwire.Cancel' internal/humanapi/*.go \| grep -v _test`; the broker's own `tools/list` order test passes: `go test ./internal/humanapi -run 'ToolList\|TestHumanToolList' -race -count=1` |
| B2 | The broker resolves a task reference (`#<issue>`, `PR #<n>`, a number, a title fragment) for `task`, `wait`, `answer` and `cancel` | slice 4 | `grep -rn 'PR #' internal/humanapi/*.go \| grep -v _test` names the resolver; a broker test calls `task` with `#42` |
| B3 | The broker's `handoff` result carries the `next` step the model follows (today the relay adds it in `internal/maku/handoffnext.go`) | slice 4 | `grep -n 'next' internal/humanapi/handoff.go internal/humanapi/mcpread.go \| head` shows `next` written into the tool result |
| B4 | `handoff` and `start` take `repository` as an argument and refuse its absence with a line that tells the agent to pass it (today the relay fills it from the workspace in `internal/maku/workspacerepo.go`) | slice 4 | `grep -n 'git remote get-url origin' internal/humanapi/*.go` (the instructions name it, as the spec's tool table says) |
| B5 | `cancel`, `answer`'s note and `start`'s confirmation are behind the developer's form or text answer on the broker, for both client IDs | slice 4 | the broker's tests for the form and text paths pass: `go test ./internal/humanapi -run 'Form\|InputRequired\|Elicit' -race -count=1` |
| B6 | No broker tool schema carries `x-mcp-header` (the relay mirrors `Mcp-Method` and `Mcp-Name` only) | slice 2 | `grep -rn 'x-mcp-header' internal/humanapi internal/mcpwire` prints nothing |
| B7 | What `tasks/result` answers for a `working` task once `/mcp` bypasses the proxy (2026-12-03: `-32600 task_working`, never blocking) | slice 4 | read `tasksResult` in `internal/humanapi/mcptasks.go`; write the answer in Task 1's note. It decides one sentence of Task 8 |
| B8 | The broker's setup answer (`GET /.well-known/maku` and `GET /api/roomctl`, `writeSetup` in `internal/humanapi/rooms.go`) carries `mcpURL` and `mcpClientID`, both omitted while `human.mcp.direct.enabled` is off | slice 3 | `grep -n 'mcpURL\|mcpClientID' internal/humanapi/rooms.go`. If either is missing, Task 5 Step 3a adds it |
| B9 | The spike's answers are recorded in the spec ("Spike results", under "Spike before slice 3"): the exact command that adds a remote server with a pre-registered client ID, for Claude Code and for OpenCode. Slice 3's candidates were `claude mcp add --transport http --client-id <id> --callback-port 8976 <name> <url>` with `claude mcp login <name>`, and for OpenCode a config entry `mcp.servers.<name>` with `type: remote`, `url` and `oauth: {client_id, scope, callback_port, redirect_uri}` with `opencode mcp auth <name>` | slice 3 | read the spec; copy what was recorded as working into Task 1's note. They are Task 5's `Direct` commands and Task 9's steps |
| B10 | A k3d factory with sign-in: an identity provider with the `maku-mcp` public client, the `/mcp` route bypass, `human.mcp.direct.enabled: true`. Slice 3's plan names the k3d identity leg, `task chart:identity:k3d`, as the OIDC install that "leaves one up" | slice 3 | `grep -n 'chart:identity:k3d' -A8 taskfile.yaml`, and read the script it runs: does it create the `maku-mcp` client and the bypass route, and does it serve a planner and a repository a task can run on? `task demo` is not it (its broker runs in `local` mode, with no identity provider and no token). Write what is missing in Task 1's note: Task 9's page lists it under "Before you start" |
| B11 | The new counters and their labels: `maku_mcp_calls_total{server, tool, outcome, client, generation}` with `generation` one of `legacy`, `modern`, `other`; `maku_mcp_waits_total{mode, outcome}`; `maku_mcp_questions_total{mode, outcome}` | slice 1 | `grep -n 'mcp_calls_total\|mcp_waits_total\|mcp_questions_total' internal/metrics/metrics.go` |
| B12 | Claude Code loads `maku-handoff` from the broker | slice 5 | `go test ./internal/humanapi -run TestSkills -race -count=1`; the setting slice 5's Task 1 recorded (its Q4) |

Code this plan relies on as it stood on 2026-12-03, which slices 1–5 are not expected to rename: in `internal/maku/mcp.go`, `type Relay`, `func (r *Relay) Serve`, `handle`, `relay`, `reply`, `forward`, `explainRelay`, `type relayed`, `mcpNeedsMaku`, `mcpNeedsRoomctl`; in `internal/maku/localtools.go`, `localCall`, `localTool`, `localEntry`, `reserve`, `release`, `callLocal`, `cancelLocal`, `callBroker`, `callName`, `idKey`, `present`, `elicitationModes`; `Checkout`, `CoordinationCheckout`, `Client.Tool`, `Discover`, `Setup`, `Agents`; the test harness in `internal/maku/mcp_test.go` (`newMCPBroker`, `mcpBroker.seen`, `relayTo`, `tok`, `session.request`, `session.send`, `session.next`).

## Verified before planning (read in the code, 2026-12-03)

| Question | Answer |
|---|---|
| What the relay does beyond forwarding | `handle` (`internal/maku/mcp.go:184`): records `initialize`'s capabilities; rewrites `tools/list` (`withLocalTools`: keeps the six and `cancel`, adds a reference hint and `handoff`'s guide, hides the rest unless `--advanced`); on `tools/call` serves seven local tools, refuses `handoff_check`, `task_note` and `task_cancel` from the model, resolves room references (`resolveCall`), fills `handoff`'s repository from the workspace (`withWorkspaceRepository`), re-renders an old broker's JSON text (`viewed`) and adds `next` (`guideHandoff`); blocks `tasks/result` by polling `tasks/get` (`taskResult`) |
| What the relay asks the client | Two requests of its own through `ask` (`mcp.go:437`): `elicitation/create` (the forms of `start`, `answer`, `cancel`, `room_checkout`, `coordination_checkout`, bounded by `elicitWait`, 5 min) and `roots/list` (`rootPaths`, bounded by `rootsWait`, 5 s) |
| Which code outside the relay uses the files to delete | `Client.Tool` (`client.go:385`) and `maku doctor` (`doctor.go:594`) build a `Relay` for `relay` and `callBroker`: both stay. `internal/maku/client.go` uses `fileInOrder`, `planShape`, `planView`, `planLabelsFor`, `issueNumber`, `issueURL`, `FiledIssue` from `start.go` for the `maku start` command; `internal/app/maku.go` uses `GH`, `GHLabel`, `GHUnlabel`, `GHAddLabel`, `StartWhy`, `ValidateAnswer`, `AppendDecision`, `GHIssues`; `doctor.go` uses `draftShape`, `StartWhy`; `checkout.go` uses `listRows` and `roomIDRE` from `roomwait.go` and `repoRE` from `start.go`; `needanswer_body.go` uses `AppendDecision`. So `start.go` and `answer.go` are not deleted whole: the CLI's helpers stay, in files renamed for what is left |
| How an older broker is handled today | Three shims, each a translation at the edge, never a second code path: `mcp_needs_roomctl` is read as `mcp_needs_maku` in `forward` and `explainRelay` (`mcp.go:317-330`, "accepted during release N"); `Client.Tool` maps `-32602 unknown tool` to `ErrUnknownTool`, "an older broker" (`client.go:373`); `viewed` (`localtools.go:374`) re-renders the JSON text of a broker older than the Markdown views. There is no version probe: the broker's version is in `GET /.well-known/maku` (`version`) and is read by `maku doctor` only |
| The config shapes `maku setup` writes today | See [the table in Task 5](#task-5-maku-setup-registers-the-direct-connection-where-it-is-proven) |
| Stale usage text | `internal/app/maku.go:125` says `skill install` writes "the factory-handoff Agent Skill"; the comment at `:697` says the same. `:187` says `mcp` serves "Maku's six tools on stdio" |
| `reference/api.md` and the prompts | The method list of `### POST /mcp` names `initialize`, `ping`, `tools/list`, `tools/call`, `tasks/get` and `tasks/result` and says "any other method is `-32601`", while `mcp.go` also serves `prompts/list` and `prompts/get` (described three paragraphs lower) |
| Where runbooks with results live | This repository has none: the site's `contributing/` section holds the procedures (`intake-functional-test.md`, `one-run-quickstart.md`), and filled results are ledgers under `docs/superpowers/plans/` (`2026-11-26-harness-screenshots-ledger.md`), which `hack/docs.sh` skips |

## The `--advanced` tools: keep or remove

| Tool | Where it runs today | Needs the developer's disk | Verdict | Reason |
|---|---|---|---|---|
| `room_tail` | broker (the relay polls its task) | no | **Pass through** | The broker's tool; the relay's `tasks/result` poll goes, the client follows the task itself |
| `room_fork` | broker | no | **Pass through** | The broker's tool |
| `coordination_plan` | broker | no | **Pass through** | The broker's tool |
| `room_checkout` | relay | **yes**: `git fetch` and `git worktree add` beside the developer's clone | **Keep, local** | Nothing on the broker can touch a clone. It loses its form (see decision 2) and its `roots/list` (decision 3) |
| `coordination_checkout` | relay | **yes**: one worktree per child and `maku-coordination.json` | **Keep, local** | As `room_checkout` |
| `coordination_open` | relay | **no**: it validates the argument and calls `Client.CoordinationDraft` (`PUT /api/coordinations/{task}/draft`) with the developer's token | **Keep for now, not for the reason the spec gives** | It needs the token, not the disk. The broker's `coordination_draft` MCP tool serves sponsored principals only (`mcp.go`, "a human drafts through PUT /api/coordinations/{task}/draft"), so removing the relay's tool would leave a human no MCP way to open a draft. Follow-up for the owner: serve `coordination_draft` to humans on the broker, then delete this tool. Not built here: it changes the broker's tool surface, which slice 4 fixed |

The relay keeps the `--advanced` flag with one meaning: **list** the three local tools after the broker's list. Without it the list is the broker's, byte for byte in its order; a local tool that is not listed still answers when called, as today.

## Design decisions of this plan

1. **The older-broker rule: translate, never fall back.** Against a broker that does not serve `start` yet, the relay answers a call to `start`, `wait`, `answer` or `cancel` with one tool error, `broker_too_old: …`, built from the broker's own `-32602 unknown tool: <name>`. It keeps no copy to fall back to: that is the point of the slice. `tools/list` passes through, so the model is never offered a tool the broker lacks. Every other tool and command works against the older broker as before. The docs give the supported pairing: a `maku` and a broker of the same minor release, the broker upgraded first.
2. **The local checkout tools no longer ask in a form.** The relay sends the client no request any more, which is what removing "its elicitation timeout handling" means, and what 2026-07-28 requires (a server sends no request; input rides in results). A branch that changes files which run code is refused over MCP with the terminal command that asks on the developer's own terminal: `maku checkout <room>` or `maku coordination checkout <parent>`. A branch without such files checks out as before. The alternative, keeping `ask` for the initialize generations only, would keep the timeout handling the spec removes and give the two generations different safety behaviour.
3. **The workspace is the directory `maku mcp` was started in.** Every supported agent starts a stdio server in the project. `Relay.Workspace` overrides it in tests.
4. **`initialize` still records what the client declared** (`recordCaps`), since `maku doctor --client` prints it. A client that speaks 2026-07-28 to the relay sends no `initialize` and is not recorded; `doctor` already says "not measured yet" for it.
5. **`maku setup` picks direct when three things hold**: the agent has a proven direct command, the broker's setup answer carries the `maku-mcp` client ID, and neither `--relay` nor `--advanced` was passed (`--advanced` means the local tools, which need the relay). Otherwise it registers the relay as today. For an agent that loads the skill over MCP, a direct setup writes no skill copy.
6. **The broker's unlisted tools `handoff_check`, `task_note` and `task_cancel` stay one more minor release.** A `maku` one release older still calls them after its forms. Their removal is later task L2, beside the old counter's (L1).

## File Structure

| File | Change | Responsibility |
|---|---|---|
| `internal/maku/mcp.go` | Modify | the pass-through: `handle`, `forward` with the 2026-07-28 headers, `olderBroker`; `ask`, `answered`, `taskResult` and their state removed |
| `internal/maku/localtools.go` | Modify | three local tools, `withLocalTools` appending them, `workspace`; `viewed`, `rootPaths`, `progress`, the six-tool ordering removed |
| `internal/maku/thinrelay_test.go` | Create | what the thin relay does and no longer does |
| `internal/maku/start.go` → `internal/maku/issuefile.go` | Rename, cut | what `maku start` still uses: `gh` filing and labelling, the plan shapes, `StartWhy` |
| `internal/maku/answer.go` → `internal/maku/issueedit.go` | Rename, cut | what `maku answer` still uses: `ValidateAnswer`, `AppendDecision`, `GHIssues` |
| `internal/maku/roomwait.go`, `cancel.go`, `handoffnext.go`, `workspacerepo.go` | Delete | (`listRows`, `roomIDRE` move to `roomref.go`; `repositoryOf` to `lessons.go`; `nextDoctor` to `mcp.go`) |
| `internal/maku/roomref.go` | Modify | reference resolution for `room_checkout` only |
| `internal/maku/checkout.go`, `coordination_checkout.go` | Modify | no form, the workspace from the process |
| `internal/maku/*_test.go` | Delete or cut | the tests of the deleted code (Task 4 lists them) |
| `internal/humanapi/mcprelay_test.go` | Rewrite | the thin relay against the real broker handler |
| `internal/app/maku.go` | Modify | the relay's wiring, `setup --relay`, the usage text |
| `internal/maku/setup.go`, `config.go` | Modify | `Agent.Direct`, `Setup.direct()`, `Config.MCPClientID` |
| `internal/maku/skill/maku-handoff/SKILL.md`, `skill/commands/maku.md`, `skill/skill_test.go` | Modify | direct first; no `maku` required |
| `website/content/docs/use/cli.md`, `reference/api.md`, `reference/metrics.md`, `status.md`, `operate/upgrading.md` | Modify | what the relay is now; the methods; the old counter's notice |
| `website/content/docs/contributing/direct-mcp-acceptance.md` | Create | the acceptance runbook, with its results table |
| `website/content/docs/contributing/_index.md` | Modify | the runbook's row |

---

### Task 1: Verify what slices 1–5 left, and record it (no code)

**Files:**
- Modify: `docs/superpowers/specs/2026-12-03-direct-mcp-connection-design.md` (append under "The relay (D12)")

- [ ] **Step 1: Run checks B1–B12** of "Depends on" and write each answer down.

- [ ] **Step 2: Stop if any of B1–B6 fails.** Report which, with the command's output. Do not delete a relay behaviour the broker does not have.

- [ ] **Step 3: Confirm nothing else calls the code to delete.**

```bash
grep -rn 'startTool\|roomWait(\|answerTool\|cancelTool\|taskResult(\|rootPaths\|guideHandoff\|withWorkspaceRepository\|resolveCall' --include='*.go' internal cmd | grep -v _test.go
```

Expected: hits in `internal/maku/mcp.go`, `localtools.go`, `start.go`, `roomwait.go`, `answer.go`, `cancel.go`, `handoffnext.go`, `workspacerepo.go` and `roomref.go` only. A hit anywhere else is a caller this plan did not see: add it to Task 4's list before going on.

- [ ] **Step 4: Record** in the spec, under "The relay (D12)", a dated list titled `Checked <date> (slice 6):` with one line per check B1–B12 (the answer and the file that shows it), and the keep-or-remove table above.

- [ ] **Step 5: Commit.**

```bash
git add docs/superpowers/specs/2026-12-03-direct-mcp-connection-design.md
git commit -m "docs(specs): record what the thin relay depends on"
```

---

### Task 2: `forward` mirrors a 2026-07-28 message into the transport's headers

A client may speak 2026-07-28 to the relay over stdio, where there are no headers. The broker requires them on HTTP: `MCP-Protocol-Version` equal to `_meta`'s version, `Mcp-Method` on every request, and `Mcp-Name` (`params.name` or `params.uri`) on `tools/call`, `prompts/get` and `resources/read`, Base64-wrapped as `=?base64?…?=` when the value is not plain visible ASCII ([Streamable HTTP, "Request Metadata"](https://modelcontextprotocol.io/specification/2026-07-28/basic/transports/streamable-http)). A modern broker also answers an unknown method with `404` and a JSON-RPC body, which today's `forward` reads as "the broker serves no /mcp".

**Files:**
- Modify: `internal/maku/mcp.go` — `forward` (the header block and the status `switch`)
- Create: `internal/maku/thinrelay_test.go`

**Interfaces:**
- Consumes: `message`, `Relay.forward(ctx context.Context, raw []byte) ([]byte, error)`, `Relay.version`.
- Produces: `func metadataHeaders(h http.Header, raw []byte, settled string)`; `func headerValue(v string) string`. `forward`'s signature is unchanged.

- [ ] **Step 1: Write the failing tests.** Create `internal/maku/thinrelay_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// modern is a 2026-07-28 request's params: p with the revision in _meta.
func modern(p map[string]any) map[string]any {
	if p == nil {
		p = map[string]any{}
	}
	p["_meta"] = map[string]any{
		"io.modelcontextprotocol/protocolVersion":    "2026-07-28",
		"io.modelcontextprotocol/clientInfo":         map[string]string{"name": "claude-code", "version": "test"},
		"io.modelcontextprotocol/clientCapabilities": map[string]any{},
	}
	return p
}

// stdio has no headers: the relay writes the ones the HTTP transport requires from the message.
func TestRelayMirrorsAModernMessageIntoTheHeaders(t *testing.T) {
	b := newMCPBroker(t)
	s := relayTo(t, b, tok)
	s.request(t, 1, "tools/list", modern(nil))
	s.request(t, 2, "tools/call", modern(map[string]any{"name": "task", "arguments": map[string]any{"task": "aaaaaaaa"}}))
	s.request(t, 3, "resources/read", modern(map[string]any{"uri": "skill://maku-handoff/SKILL.md"}))
	s.request(t, 4, "prompts/get", modern(map[string]any{"name": "handoff"}))
	_, headers := b.seen()
	for i, want := range []struct{ method, name string }{
		{"tools/list", ""}, {"tools/call", "task"}, {"resources/read", "skill://maku-handoff/SKILL.md"}, {"prompts/get", "handoff"},
	} {
		h := headers[i]
		if h.Get("MCP-Protocol-Version") != "2026-07-28" || h.Get("Mcp-Method") != want.method || h.Get("Mcp-Name") != want.name {
			t.Errorf("%s: version %q, method %q, name %q", want.method, h.Get("MCP-Protocol-Version"), h.Get("Mcp-Method"), h.Get("Mcp-Name"))
		}
	}
}

// An initialize-generation message keeps today's one header: the revision initialize settled on.
func TestRelayKeepsTheSettledVersionForAnOlderClient(t *testing.T) {
	b := newMCPBroker(t)
	s := relayTo(t, b, tok)
	s.request(t, 1, "initialize", map[string]any{"protocolVersion": "2025-11-25", "capabilities": map[string]any{}})
	s.request(t, 2, "tools/list", map[string]any{})
	_, headers := b.seen()
	if h := headers[1]; h.Get("MCP-Protocol-Version") != "2025-11-25" || h.Get("Mcp-Method") != "" {
		t.Fatalf("version %q, method %q", h.Get("MCP-Protocol-Version"), h.Get("Mcp-Method"))
	}
}

func TestHeaderValue(t *testing.T) {
	for name, c := range map[string]struct{ in, want string }{
		"plain ASCII passes":             {"get_weather", "get_weather"},
		"a URI passes":                   {"skill://maku-handoff/SKILL.md", "skill://maku-handoff/SKILL.md"},
		"non-ASCII is wrapped":           {"Hello, 世界", "=?base64?SGVsbG8sIOS4lueVjA==?="},
		"padding spaces are wrapped":     {" padded ", "=?base64?IHBhZGRlZCA=?="},
		"a newline is wrapped":           {"line1\nline2", "=?base64?bGluZTEKbGluZTI=?="},
		"a sentinel look-alike is wrapped": {"=?base64?literal?=", "=?base64?PT9iYXNlNjQ/bGl0ZXJhbD89?="},
	} {
		t.Run(name, func(t *testing.T) {
			if got := headerValue(c.in); got != c.want {
				t.Fatalf("%q, want %q", got, c.want)
			}
		})
	}
}

// A modern broker answers an unknown method with 404 and a JSON-RPC error: that is an answer to
// relay, not a broker without /mcp.
func TestRelayPassesAModernMethodNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m message
		_ = json.NewDecoder(r.Body).Decode(&m)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32601, "message": "method not found: nope"}})
	}))
	t.Cleanup(srv.Close)
	s := relayTo(t, &mcpBroker{srv: srv}, tok)
	out := s.request(t, 1, "nope", modern(nil))
	e, _ := out["error"].(map[string]any)
	if e == nil || e["code"] != float64(-32601) {
		t.Fatalf("%v", out)
	}
	// A 404 with no JSON-RPC body is still a broker with /mcp off.
	plain := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(plain.Close)
	s = relayTo(t, &mcpBroker{srv: plain}, tok)
	out = s.request(t, 1, "tools/call", map[string]any{"name": "task"})
	if text := resultText(out); !strings.HasPrefix(text, "mcp_off") {
		t.Fatalf("%v", out)
	}
}

// resultText is a tools/call answer's first text.
func resultText(out map[string]any) string {
	res, _ := out["result"].(map[string]any)
	content, _ := res["content"].([]any)
	if len(content) == 0 {
		return ""
	}
	text, _ := content[0].(map[string]any)["text"].(string)
	return text
}
```

- [ ] **Step 2: Run them and see them fail.**

```bash
go test ./internal/maku -run 'TestRelayMirrors|TestRelayKeepsTheSettled|TestHeaderValue|TestRelayPassesAModern' -race -count=1
```

Expected: build failure, `undefined: headerValue`. (If an existing helper named `resultText` exists in the package's tests, `resultText redeclared`: delete this file's copy and use the existing one.)

- [ ] **Step 3: Implement.** In `internal/maku/mcp.go`, add `"encoding/base64"` to the imports, and add after `forward`:

```go
// metadataHeaders writes the request metadata the HTTP transport requires for raw. A 2026-07-28
// message names its revision in _meta: it is mirrored with the method and, for the three methods
// that have one, the name. Any other message carries the revision initialize settled on, if any.
func metadataHeaders(h http.Header, raw []byte, settled string) {
	var m struct {
		Method string `json:"method"`
		Params struct {
			Name string                     `json:"name"`
			URI  string                     `json:"uri"`
			Meta map[string]json.RawMessage `json:"_meta"`
		} `json:"params"`
	}
	_ = json.Unmarshal(raw, &m)
	var version string
	_ = json.Unmarshal(m.Params.Meta["io.modelcontextprotocol/protocolVersion"], &version)
	if version == "" {
		if settled != "" {
			h.Set("MCP-Protocol-Version", settled)
		}
		return
	}
	h.Set("MCP-Protocol-Version", version)
	h.Set("Mcp-Method", m.Method)
	name := ""
	switch m.Method {
	case "tools/call", "prompts/get":
		name = m.Params.Name
	case "resources/read":
		name = m.Params.URI
	}
	if name != "" {
		h.Set("Mcp-Name", headerValue(name))
	}
}

// headerValue is v as an Mcp-Name value: as it is when it is visible ASCII with no space at either
// end and does not look like the sentinel, else the transport's Base64 form of its UTF-8 bytes.
func headerValue(v string) string {
	plain := v == strings.TrimSpace(v) && !(strings.HasPrefix(v, "=?base64?") && strings.HasSuffix(v, "?="))
	for i := 0; plain && i < len(v); i++ {
		plain = v[i] >= 0x20 && v[i] <= 0x7e
	}
	if plain {
		return v
	}
	return "=?base64?" + base64.StdEncoding.EncodeToString([]byte(v)) + "?="
}
```

In `forward`, replace

```go
	r.mu.Lock()
	if r.version != "" {
		req.Header.Set("MCP-Protocol-Version", r.version)
	}
	r.mu.Unlock()
```

with

```go
	r.mu.Lock()
	settled := r.version
	r.mu.Unlock()
	metadataHeaders(req.Header, raw, settled)
```

and replace the line

```go
	case http.StatusOK, http.StatusBadRequest: // a 400 carries a JSON-RPC error: the protocol version
```

with

```go
	// A 400 carries a JSON-RPC error (the protocol version, a header mismatch), and so does a
	// 2026-07-28 broker's 404 for a method it does not serve; a 404 with any other body is no /mcp.
	case http.StatusOK, http.StatusBadRequest, http.StatusNotFound:
```

(the `if` under it already takes a non-200 only when its `Content-Type` is `application/json`).

- [ ] **Step 4: Run the tests.**

```bash
go test ./internal/maku -run 'TestRelay|TestHeaderValue' -race -count=1
```

Expected: PASS, the existing relay tests included (`TestRelayCarriesTheTokenAndTheVersion`, `TestRelayExplainsRefusals`).

- [ ] **Step 5: Commit.**

```bash
git add internal/maku/mcp.go internal/maku/thinrelay_test.go
git commit -m "feat(maku): relay a 2026-07-28 message with the transport's headers"
```

---

### Task 3: The relay becomes a pass-through

**Files:**
- Modify: `internal/maku/mcp.go` — `Serve` (the wait pool), `handle`, `Relay` (new field `Workspace`)
- Modify: `internal/maku/localtools.go` — `buildHandlers`, `localEntries`, `withLocalTools`, `workspace`, `callLocal`
- Modify: `internal/maku/checkout.go:591-634` (`roomCheckout`), `:170-180` (the refusal's fix); `internal/maku/coordination_checkout.go:402-443` (`coordinationCheckout`), `:129-134`
- Test: `internal/maku/thinrelay_test.go` (append)

**Interfaces:**
- Consumes: `metadataHeaders` (Task 2); `relayed`, `mcpwire.ToolError`, `mcpwire.Response`, `callName`.
- Produces: `Relay.Workspace string`; `func (r *Relay) workspace() (string, error)` (no context: it asks nobody); `func withLocalTools(res json.RawMessage) (json.RawMessage, error)` (one argument: it appends, it no longer filters); `func olderBroker(name string, err error) (string, bool)`; `const brokerTooOld = "broker_too_old"`; `var movedTools = []string{mcpwire.Start, mcpwire.Wait, mcpwire.Answer, mcpwire.Cancel}`.

- [ ] **Step 1: Write the failing tests.** Append to `internal/maku/thinrelay_test.go` (add `"fmt"`, `"slices"` and `"time"` to its imports):

```go
// newBrokerTools is the list of a broker that serves the developer loop itself, in its fixed order.
func newBrokerTools() []any {
	var tools []any
	for _, n := range []string{"start", "wait", "answer", "cancel", "task", "inbox", "handoff"} {
		tools = append(tools, map[string]any{"name": n, "description": "the broker's " + n, "inputSchema": map[string]any{"type": "object"}})
	}
	return tools
}

// toolNames is a tools/list answer's names, in order.
func toolNames(t *testing.T, out map[string]any) []string {
	t.Helper()
	res, _ := out["result"].(map[string]any)
	list, ok := res["tools"].([]any)
	if !ok {
		t.Fatalf("no tools: %v", out)
	}
	var names []string
	for _, raw := range list {
		names = append(names, fmt.Sprint(raw.(map[string]any)["name"]))
	}
	return names
}

// D12: the four tools are the broker's. The relay forwards each call once, as the client sent it.
func TestRelayForwardsTheDeveloperLoop(t *testing.T) {
	b := newMCPBroker(t)
	b.tools = newBrokerTools()
	s := relayTo(t, b, tok)
	for i, name := range []string{"start", "wait", "answer", "cancel"} {
		args := map[string]any{"task": "#42", "note": name}
		if out := s.request(t, i+1, "tools/call", map[string]any{"name": name, "arguments": args}); out["error"] != nil {
			t.Fatalf("%s: %v", name, out)
		}
	}
	// One request to the broker per call: no rooms_list to resolve the reference, no handoff_check.
	if methods, _ := b.seen(); len(methods) != 4 {
		t.Fatalf("the broker saw %v, want one request per call", methods)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.calls) != 4 {
		t.Fatalf("the broker saw %+v, want one call per tool", b.calls)
	}
	for i, name := range []string{"start", "wait", "answer", "cancel"} {
		// The reference goes as typed: the broker resolves it now.
		if c := b.calls[i]; c.Name != name || c.Args["task"] != "#42" || c.Args["note"] != name {
			t.Errorf("call %d: %+v", i, c)
		}
	}
}

// The list is the broker's, as it is; --advanced appends the tools that work on this machine.
func TestRelayListsTheBrokersToolsThenItsOwn(t *testing.T) {
	want := []string{"start", "wait", "answer", "cancel", "task", "inbox", "handoff"}
	for name, c := range map[string]struct {
		advanced bool
		local    []string
	}{
		"by default":      {false, nil},
		"with --advanced": {true, []string{"room_checkout", "coordination_checkout", "coordination_open"}},
	} {
		t.Run(name, func(t *testing.T) {
			b := newMCPBroker(t)
			b.tools = newBrokerTools()
			s := relayTo(t, b, tok, func(r *Relay) { r.Advanced = c.advanced })
			out := s.request(t, 1, "tools/list", map[string]any{})
			if got := toolNames(t, out); !slices.Equal(got, append(slices.Clone(want), c.local...)) {
				t.Fatalf("%v", got)
			}
			first := out["result"].(map[string]any)["tools"].([]any)[0].(map[string]any)
			if first["description"] != "the broker's start" {
				t.Errorf("the relay rewrote the broker's entry: %v", first)
			}
		})
	}
}

// The relay polled tasks/get and blocked tasks/result for its client. The client follows its own
// task now: one request in, one request out.
func TestRelayForwardsTasksResultOnce(t *testing.T) {
	b := newMCPBroker(t)
	b.polls = 3
	s := relayTo(t, b, tok)
	s.request(t, 1, "tasks/result", map[string]any{"taskId": "tail.x"})
	if methods, _ := b.seen(); !slices.Equal(methods, []string{"tasks/result"}) {
		t.Fatalf("the broker saw %v", methods)
	}
}

// The relay sends the client no request of its own: no roots/list, no elicitation/create. A client
// that declares both gets answers and nothing else.
func TestRelayAsksTheClientNothing(t *testing.T) {
	b := newMCPBroker(t)
	b.tools = newBrokerTools()
	s := relayTo(t, b, tok, func(r *Relay) { r.Advanced = true; r.Workspace = t.TempDir() })
	s.request(t, 1, "initialize", map[string]any{"protocolVersion": "2025-11-25",
		"capabilities": map[string]any{"roots": map[string]any{}, "elicitation": map[string]any{"form": map[string]any{}, "url": map[string]any{}}}})
	for i, call := range []map[string]any{
		{"name": "handoff", "arguments": map[string]any{"text": "fix the dead link"}},
		{"name": "start", "arguments": map[string]any{"id": "h1"}},
		{"name": "room_checkout", "arguments": map[string]any{"room": "aaaaaaaa"}},
	} {
		out := s.request(t, i+2, "tools/call", call)
		if out["method"] != nil {
			t.Fatalf("the relay asked the client %v", out)
		}
	}
	select {
	case m := <-s.lines:
		t.Fatalf("an unasked message: %v", m)
	case <-time.After(100 * time.Millisecond):
	}
}

// The older-broker rule: a broker that does not serve start yet says "unknown tool", and the relay
// has no copy to fall back to. It says so in one line the model can show.
func TestRelayNamesAnOlderBroker(t *testing.T) {
	b := newMCPBroker(t)
	b.tools = []any{map[string]any{"name": "handoff"}, map[string]any{"name": "task"}, map[string]any{"name": "inbox"}}
	s := relayTo(t, b, tok)
	for i, name := range []string{"start", "wait", "answer", "cancel"} {
		out := s.request(t, i+1, "tools/call", map[string]any{"name": name, "arguments": map[string]any{}})
		res, _ := out["result"].(map[string]any)
		if res["isError"] != true || !strings.HasPrefix(resultText(out), "broker_too_old: ") || !strings.Contains(resultText(out), name) {
			t.Errorf("%s: %v", name, out)
		}
	}
	// Any other unknown tool keeps the broker's own error.
	out := s.request(t, 9, "tools/call", map[string]any{"name": "nope"})
	if e, _ := out["error"].(map[string]any); e == nil || e["code"] != float64(-32602) {
		t.Fatalf("%v", out)
	}
	// And the list offers nothing the broker lacks.
	if got := toolNames(t, s.request(t, 10, "tools/list", map[string]any{})); !slices.Equal(got, []string{"handoff", "task", "inbox"}) {
		t.Fatalf("%v", got)
	}
}

// A local tool's result on a 2026-07-28 call says it is complete, as every result of that revision.
func TestRelayLocalResultIsCompleteOnAModernCall(t *testing.T) {
	b := newMCPBroker(t)
	s := relayTo(t, b, tok, func(r *Relay) {
		r.handlers = map[string]localTool{"room_checkout": func(context.Context, *Relay, localCall) any {
			return mcpwire.ToolError("refused: test")
		}}
	})
	out := s.request(t, 1, "tools/call", modern(map[string]any{"name": "room_checkout", "arguments": map[string]any{}}))
	if res, _ := out["result"].(map[string]any); res["resultType"] != "complete" || res["isError"] != true {
		t.Fatalf("%v", out)
	}
	out = s.request(t, 2, "tools/call", map[string]any{"name": "room_checkout", "arguments": map[string]any{}})
	if res, _ := out["result"].(map[string]any); res["resultType"] != nil {
		t.Fatalf("an initialize-generation result gained a field: %v", out)
	}
}
```

Add `"context"` and `"github.com/Smana/maku/internal/mcpwire"` to the file's imports for the last test.

- [ ] **Step 2: Run them and see them fail.**

```bash
go test ./internal/maku -run 'TestRelayForwardsTheDeveloperLoop|TestRelayListsTheBrokers|TestRelayForwardsTasksResultOnce|TestRelayAsksTheClientNothing|TestRelayNamesAnOlderBroker|TestRelayLocalResultIsComplete' -race -count=1
```

Expected: build failure, `r.Workspace undefined`. After Step 3's field alone it would fail on behaviour: `the broker saw [] , want one call per tool` (the relay serves `start` itself), `the broker saw [tasks/get tasks/get tasks/get tasks/get tasks/result]`, and `the relay asked the client map[method:roots/list …]`.

- [ ] **Step 3: Implement the pass-through.**

**3a. `internal/maku/mcp.go`, the `Relay` struct.** Add, after the `Git Git` field:

```go
	// Workspace is where the developer works; empty is the directory maku mcp was started in, which
	// is the project for every agent that starts a stdio server. Tests set it.
	Workspace string
```

**3b. `Serve`.** The wait pool goes with the local `wait`. Replace

```go
	// A room_wait sleeps for minutes: it has a pool of its own, so waits never take the slots of
	// the requests that answer at once, and no more than maxWaits are ever watching.
	gw := &errgroup.Group{}
	gw.SetLimit(maxWaits)
```

with nothing, replace

```go
		pool, busy := g, "busy: 8 requests in flight"
		if pre != nil && pre.call.Name == mcpwire.Wait {
			pool, busy = gw, "busy: 8 wait calls in flight"
		}
		if !pool.TryGo(func() error { r.handle(ctx, m, raw, pre); return nil }) {
			r.release(pre)
			r.write(mcpwire.Response(m.ID, nil, &mcpwire.Error{Code: mcpwire.InternalError, Message: busy}))
		}
```

with

```go
		if !g.TryGo(func() error { r.handle(ctx, m, raw, pre); return nil }) {
			r.release(pre)
			r.write(mcpwire.Response(m.ID, nil, &mcpwire.Error{Code: mcpwire.InternalError, Message: "busy: 8 requests in flight"}))
		}
```

delete the `_ = gw.Wait()` line, and delete the `if m.Method == "" { r.answered(m); continue }` block's body so that it reads:

```go
		if m.Method == "" { // an answer: the relay asks the client nothing, so there is none to take
			continue
		}
```

**3c. `handle`.** Replace the whole `switch m.Method { … }` with:

```go
	switch m.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
			Capabilities    struct {
				Elicitation json.RawMessage `json:"elicitation"`
				Roots       json.RawMessage `json:"roots"`
				Prompts     json.RawMessage `json:"prompts"`
			} `json:"capabilities"`
			ClientInfo struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"clientInfo"`
		}
		_ = json.Unmarshal(m.Params, &p)
		res, err := r.relay(ctx, raw)
		if err == nil {
			var v struct {
				ProtocolVersion string `json:"protocolVersion"`
			}
			if json.Unmarshal(res, &v) == nil {
				r.mu.Lock()
				r.version = v.ProtocolVersion
				r.mu.Unlock()
			}
		}
		// Whatever the broker answered, this client has now declared itself: what a later
		// `maku doctor --client <name>` may say about it is what is recorded here (fast-follow 4).
		forms, urls := elicitationModes(p.Capabilities.Elicitation)
		r.recordCaps(Caps{Client: p.ClientInfo.Name, Version: p.ClientInfo.Version, Protocol: p.ProtocolVersion,
			Forms: forms, URLs: urls, Roots: present(p.Capabilities.Roots), Prompts: present(p.Capabilities.Prompts)})
		r.reply(m, res, err)
	case "tools/list":
		res, err := r.relay(ctx, raw)
		if err == nil && r.Advanced {
			res, err = withLocalTools(res)
		}
		r.reply(m, res, err)
	case "tools/call":
		if pre != nil {
			r.callLocal(m, pre)
			return
		}
		res, err := r.relay(ctx, raw)
		if msg, old := olderBroker(callName(m.Params), err); old {
			r.write(mcpwire.Response(m.ID, mcpwire.ToolError(msg), nil))
			return
		}
		r.reply(m, res, err)
	default:
		res, err := r.relay(ctx, raw)
		r.reply(m, res, err)
	}
```

Add, after `explainRelay`:

```go
// movedTools are the tools maku mcp served itself until the broker took them over.
var movedTools = []string{mcpwire.Start, mcpwire.Wait, mcpwire.Answer, mcpwire.Cancel}

// brokerTooOld is the reason a call to one of movedTools fails against a broker that does not serve
// it yet.
const brokerTooOld = "broker_too_old"

// olderBroker reads err as an older broker's answer to one of movedTools: its -32602 "unknown tool".
// maku mcp keeps no copy of those tools to fall back to, so the answer is the one line the developer
// acts on.
func olderBroker(name string, err error) (string, bool) {
	var rel relayed
	if !slices.Contains(movedTools, name) || !errors.As(err, &rel) {
		return "", false
	}
	var e struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if json.Unmarshal(rel.e, &e) != nil || e.Code != mcpwire.InvalidParams || !strings.HasPrefix(strings.ToLower(e.Message), "unknown tool") {
		return "", false
	}
	return brokerTooOld + ": this broker does not serve " + name + " yet, and maku mcp no longer does. " +
		"Ask its operator to upgrade Maku, or install the maku release that matches the broker.\n" +
		"next: show the developer this line as it is and stop", true
}
```

and add `"slices"` to the imports.

**3d. `internal/maku/localtools.go`.** Replace `buildHandlers`, `localEntries`, `sixTools`, `advancedTools` and `withLocalTools` with:

```go
func buildHandlers() map[string]localTool {
	return map[string]localTool{
		toolRoomCheckout: func(ctx context.Context, r *Relay, c localCall) any { return r.roomCheckout(ctx, c) },
		toolCoordinationCheckout: func(ctx context.Context, r *Relay, c localCall) any {
			return r.coordinationCheckout(ctx, c)
		},
		toolCoordinationOpen: func(ctx context.Context, r *Relay, c localCall) any {
			return r.coordinationOpen(ctx, c)
		},
	}
}

// localEntries are the local tools' tools/list entries, in the order --advanced appends them.
var localEntries = []any{
	roomCheckoutEntry,
	coordinationCheckoutEntry,
	coordinationOpenEntry,
}

// withLocalTools appends the local tools to the broker's tools/list result. The broker's entries
// stay byte for byte and in its order; a name the broker already lists is the broker's.
func withLocalTools(res json.RawMessage) (json.RawMessage, error) {
	var list map[string]json.RawMessage
	if err := json.Unmarshal(res, &list); err != nil {
		return nil, fmt.Errorf("tools/list: %w", err)
	}
	var tools []json.RawMessage
	if err := json.Unmarshal(list["tools"], &tools); err != nil {
		return nil, fmt.Errorf("tools/list: %w", err)
	}
	listed := map[string]bool{}
	for _, t := range tools {
		listed[callName(t)] = true
	}
	for _, e := range localEntries {
		entry, _ := e.(map[string]any)
		if listed[fmt.Sprint(entry["name"])] {
			continue
		}
		b, err := json.Marshal(entry)
		if err != nil {
			return nil, err
		}
		tools = append(tools, b)
	}
	b, err := json.Marshal(tools)
	if err != nil {
		return nil, err
	}
	list["tools"] = b
	return json.Marshal(list)
}
```

Replace `workspace` and delete `rootPaths`:

```go
// workspace is where the developer works: Workspace, else the directory maku mcp was started in.
func (r *Relay) workspace() (string, error) {
	if r.Workspace != "" {
		return r.Workspace, nil
	}
	return os.Getwd()
}
```

In `reserve`, read the revision so `callLocal` can mark a modern result. Add a field `Modern bool` to `localCall` (`// the call names a 2026-07-28 revision in _meta: its result says resultType`), extend the struct `reserve` decodes into:

```go
		Meta struct {
			ProgressToken json.RawMessage `json:"progressToken"`
			Version       string          `json:"io.modelcontextprotocol/protocolVersion"`
		} `json:"_meta"`
```

and set `Modern: c.Meta.Version != ""` in the `localCall` it builds. In `callLocal`, after `res := e.tool(e.ctx, r, e.call)`, add:

```go
	if out, ok := res.(map[string]any); ok && e.call.Modern {
		out["resultType"] = "complete"
	}
```

**3e. The two checkout tools.** In `internal/maku/checkout.go`, `roomCheckout`: replace

```go
	dir, err := r.workspace(ctx)
	if err != nil {
		return mcpwire.ToolError("not_checked_out: " + OneLine(err.Error()))
	}
	r.mu.Lock()
	forms := r.forms
	r.mu.Unlock()
	co := Checkout{Git: r.Git, Workspace: dir, Room: a.Room, Repository: row.Repository, PR: row.PR}
	if forms {
		co.Confirm = func(ctx context.Context, files []string, more int) (bool, error) {
			return r.confirmCheckout(ctx, row.Repository, a.Room, files, more)
		}
	}
```

with

```go
	dir, err := r.workspace()
	if err != nil {
		return mcpwire.ToolError("not_checked_out: " + OneLine(err.Error()))
	}
	// No Confirm: maku mcp asks the client nothing. A branch that changes files which run code is
	// refused with the terminal command, where the developer is asked on their own terminal.
	co := Checkout{Git: r.Git, Workspace: dir, Room: a.Room, Repository: row.Repository, PR: row.PR}
```

and delete `confirmCheckout` and `confirmForm`. In `Checkout.Run`, replace the `Confirm == nil` refusal's fix `"read them in the pull request, then check the branch out yourself"` with `"read them in the pull request, then run maku checkout "+c.Room+" in a terminal, which asks you"`.

In `internal/maku/coordination_checkout.go`, `coordinationCheckout`: the same two replacements (`r.workspace()`, no `forms`, no `co.Confirm`), and in `CoordinationCheckout.Run` replace the fix `"read them in the pull requests, then check the children out yourself"` with `"read them in the pull requests, then run maku coordination checkout "+c.Document.Parent+" in a terminal, which asks you"`. (Check the document's field that holds the parent's room id with `grep -n 'type CheckoutDocument' -A12 internal/coordinationview/*.go`, and use it.)

Update the two tools' `description` strings: in `roomCheckoutEntry`, replace `it asks the developer in a form, and refuses where the client cannot show one.` with `it refuses and gives the terminal command that asks the developer.`; in `coordinationCheckoutEntry`, replace `and asks the developer in one form before files that run code.` with `and refuses a family that changes files which run code, giving the terminal command that asks the developer.`

- [ ] **Step 4: Make it build.** The old code that the new `handle` no longer calls still compiles as long as it is referenced or exported; what breaks now is what called the changed signatures. Fix exactly these, and nothing else in this task:

| Compile error | Fix |
|---|---|
| `r.rootPaths undefined` in `workspacerepo.go` | delete `withWorkspaceRepository` and `fillWorkspaceRepository` now: nothing calls them after 3c. The rest of the file is Task 4's |
| an import no longer used (`slices` in `localtools.go`, `net/url`) | delete the import |
| a `_test.go` file that no longer compiles (`sixTools`, `advancedTools`, `withLocalTools(res, …)`, `r.workspace(ctx)`, `rootPaths`, `confirmForm`) | delete that test function now; each is on Task 4 Step 3's list. A package whose tests do not compile runs none of them, the new ones included |
| a function nothing calls any more (`answered`, `taskResult`, `viewed`, `guideHandoff`, `resolveCall`) | leave it: Go compiles it, and Task 4 deletes it |

```bash
go build ./... && go vet ./internal/maku
```

Expected: exit 0.

- [ ] **Step 5: Run the new tests.**

```bash
go test ./internal/maku -run 'TestRelayForwardsTheDeveloperLoop|TestRelayListsTheBrokers|TestRelayForwardsTasksResultOnce|TestRelayAsksTheClientNothing|TestRelayNamesAnOlderBroker|TestRelayLocalResultIsComplete|TestRelayMirrors|TestHeaderValue' -race -count=1
```

Expected: PASS. The rest of the package's tests are red until Task 4 (they test the code this task disconnected); that is why the two tasks are pushed together.

- [ ] **Step 6: Commit.**

```bash
git add internal/maku/mcp.go internal/maku/localtools.go internal/maku/checkout.go internal/maku/coordination_checkout.go internal/maku/workspacerepo.go internal/maku/thinrelay_test.go
git add -u internal/maku
git commit -m "feat(maku)!: maku mcp forwards start, wait, answer and cancel to the broker"
```

---

### Task 4: Delete what only the four tools used

No new behaviour: Task 3's tests are the proof, the compiler and the `unused` linter are the arbiters. Work file by file; after each, `go build ./... && go vet ./internal/maku ./internal/app ./internal/humanapi`.

**Files:** as listed in the two tables below.

**Interfaces:**
- Consumes: the thin relay of Task 3.
- Produces: nothing new. Exported names that stay keep their signatures: `IssueFiler`, `Labeler`, `GH`, `GHLabel`, `GHUnlabel`, `GHAddLabel`, `FiledIssue`, `StartWhy`, `ValidateAnswer`, `AppendDecision`, `IssueEditor`, `IssueSnapshot`, `IssueComment`, `GHIssues`.

- [ ] **Step 1: Move what stays, then delete.** Use `git mv` so history follows the helpers.

| File | What stays (move it first) | What goes |
|---|---|---|
| `internal/maku/start.go` → `git mv` to `internal/maku/issuefile.go` | `IssueFiler`, `Labeler`, `readyLabel` (if still referenced), `planShape`, `planView`, `governed` with `planLabels` and `planLabelsFor`, `dollars` (if still referenced), `draftShape`, `repoRE`, `titleRE` (if still referenced), `withDependsOn`, `FiledIssue`, `fileInOrder`, `issueURL`, `issueNumber`, `GHLabel`, `GHUnlabel`, `GHAddLabel`, `ghTimeout`, `maxGHOutput`, `GH`, `ghArgs`, `capped`, `startWhyFixes`, `StartWhy` | `startDescription`, `startEntry`, `startArgs`, `needsConfirmation`, `workflowChoice` and its methods, `handoffCheckShape` and its methods, `parseRenderedWorkflow`, `checkHandoff`, `startTool`, `fileWholePlan`, `workflowChoiceLabel`, `renderStartCard`, `fallbackCommand`, `shQuote`, `formBool`, `formString`, `startFallbackNext`, `startFromHandoff`, `awaitRoom`, `cardResult`, `cardText` |
| `internal/maku/answer.go` → `git mv` to `internal/maku/issueedit.go` | `ValidateAnswer`, `AppendDecision`, `issueHeading`, `IssueComment`, `IssueSnapshot`, `IssueEditor`, `GHIssues` with `View` and `EditBody`, `maxGHIssueViewOutput`, `cappedIssueView` | `needsAuthorLabel`, `scopeQuestion`, `needsAuthorMarker`, `publicBounceQuestion`, `answerDescription`, `answerEntry`, `answerArgs`, `answerTaskShape`, `resolveTaskIssue`, `answerTool`, `answerNote`, `answerOpenQuestion` |
| `internal/maku/roomwait.go` → delete | `listRows` and `roomIDRE` → `internal/maku/roomref.go` | everything else (`waitDefault` … `roomLink`, `maxWaits`, `urlMode`) |
| `internal/maku/cancel.go` → delete | nothing | all of it (`toolTaskCancel`, `cancelEntry`, `cancelArgs`, `cancelTool`) |
| `internal/maku/handoffnext.go` → delete | `nextDoctor` → `internal/maku/mcp.go`, beside `explainRelay`, its one user | all the rest (`handoffGuide`, `guideHandoffEntry`, `tidyHandoffArgs`, `handoffRefusalNext`, `guideHandoff`, `withNext`, `handoffFailed`, `startRefusalNext`, the `next…` constants) |
| `internal/maku/workspacerepo.go` → delete | `repositoryOf` → `internal/maku/lessons.go`, its one user (with `originURL`, `originRepository` and `readGitFile` only if `lessons.go` uses them: check with `grep -n 'originRepository\|originURL\|readGitFile' internal/maku/lessons.go`) | `withWorkspaceRepository`, `fillWorkspaceRepository`, `maxHandoffContext`, `repositoryRE` (if unreferenced) |
| `internal/maku/roomref.go` | `refRE`, `minFragment`, `match`, `matchRef`, `resolveRef`, `resolveArgs` (`room_checkout` resolves its own reference), plus the moved `listRows`, `roomIDRE` | `roomRefTools`, `refHint`, `refSchema`, and `resolveCall` in `mcp.go` |
| `internal/maku/localtools.go` | `localCall`, `localTool`, `localHandlers`, `buildHandlers`, `localEntries`, `withLocalTools`, `present`, `elicitationModes`, `handler`, `localEntry`, `callName`, `idKey`, `reserve`, `release`, `callLocal`, `cancelLocal`, `callBroker`, `workspace` | `progress` (its one user was `wait`), `viewed` (the shim for a broker older than the Markdown views, several releases gone), the imports they alone used (`net/url`, `time`, `roomview`, `summary`) |
| `internal/maku/mcp.go` | everything Task 3 left in use | constants `defaultPoll`, `maxPoll`, `roomWait`, `rootsWait`, `defaultElicitWait`, `elicitWait`, `defaultTaskResultWait`, `taskResultWait`; `Relay` fields `File`, `Issues`, `FactoryLogin`, `Label`, `Unlabel`, `ClassLabel`, `RoomWait`, `After`, `RootsWait`, `forms`, `urls`, `roots`, `waiting`, `nextID` (keep `nextID` if `callBroker` still uses it), `handoffFails`; functions `taskResult`, `after`, `ask`, `answered`; the `r.waiting` initialisation in `Serve`; the struct's doc comment, rewritten below |

Replace the `Relay` doc comment with:

```go
// Relay is maku mcp: an MCP server on stdio for a coding agent that cannot connect to the broker
// itself. It forwards every message to the broker's /mcp with the developer's token, as it is, and
// adds only the tools that work on the developer's disk (room_checkout, coordination_checkout) and
// coordination_open. It sends the client no request of its own.
```

- [ ] **Step 2: The callers.** In `internal/app/maku.go`, `func (r Maku) mcp`, replace the `relay := &maku.Relay{…}` literal with:

```go
	relay := &maku.Relay{URL: cfg.URL, HC: r.HC, Token: maku.SharedToken(r.HC, cfg, tokPath), Dir: r.Dir, Advanced: advanced,
		Log: slog.New(slog.NewTextHandler(hints, nil))}
```

`internal/maku/doctor.go:594` and `internal/maku/client.go:385` build a `Relay` with `URL`, `HC`, `Token` (and `version`): unchanged.

- [ ] **Step 3: The tests of deleted code.**

| Test file | Action |
|---|---|
| `internal/maku/start_test.go` | Keep the functions that test what stays (`StartWhy`, `planShape`, `governed.planLabels`, `fileInOrder`); delete those that call `startTool`, `checkHandoff`, `renderStartCard`, `workflowChoice` or a session's `start` |
| `internal/maku/roomwait_test.go`, `cancel_test.go`, `handoffnext_test.go` | Delete |
| `internal/maku/answer_test.go` | Delete the functions that call `answerTool` or `publicBounceQuestion`; keep any that test `ValidateAnswer` or `AppendDecision` (most are in `issueeditor_test.go`, which stays) |
| `internal/maku/workspacerepo_test.go` | Keep `TestOriginRepository` only if `originRepository` moved to `lessons.go` (then move the test to `lessons_test.go`); delete `TestHandoffTakesTheRepositoryFromTheWorkspace`, `TestHandoffContinuationIsNotFilled` |
| `internal/maku/gh_test.go` | Delete `TestFallbackCommandQuoting` (`fallbackCommand` is gone); the rest stays |
| `internal/maku/toollist_test.go` | Delete `TestDefaultListIsTheSix`, `TestAdvancedListAddsRareTools`, `TestReplacedToolsAreGone`, `TestTaskArgumentTakesReferences` and `brokerTools`/`listNames` once unused: `TestRelayListsTheBrokersToolsThenItsOwn` replaces them |
| `internal/maku/roomref_test.go` | Keep the `matchRef` and `resolveRef` tests and the ones through `room_checkout`; delete `TestRoomTailAndForkResolveReferences`, `TestRoomWaitResolvesReferences`, `TestToolsListAcceptsReferences` |
| `internal/maku/mcp_test.go` | Delete `TestRelayBlocksTasksResult`, `TestRelayBoundsTasksResult`, `TestRelayRendersForAnOlderBroker`, `TestRelayPassesANewBrokersView`, `TestViewedKeepsWhatItCannotRender`, `TestRelayListsLocalTools`, `TestRelayProgressNeedsAToken`, `TestRelayProgressOmitsAnUnknownTotal`, `TestRelayWorkspaceFromRoots`, `TestRelayDuplicateAndLateAskResponsesDoNotDeadlock`. Keep the token, notification-order, refusal, cancellation, `idKey`, `callBroker` and `mcp_needs` tests. In `relayTo`, delete the `After:` field of the `Relay` literal. In `newMCPBroker`, the `issue_draft` and `tasks/get` cases may stay |
| `internal/maku/capabilities_test.go` | Unchanged: `initialize` is still recorded |
| `internal/maku/checkout_test.go` | In `checkoutCall` (`:411`), stop answering `roots/list` and `elicitation/create`: set the workspace with `relayTo(…, func(r *Relay) { r.Workspace = ws })` and read one answer. Rewrite `TestCheckoutOriginForms`'s MCP rows and `TestCheckoutRefusesFlaggedFilesWithoutForms` to expect, for a branch with flagged files, `refused:` and the text `run maku checkout <room> in a terminal`. Delete `TestRelayCheckoutFormShowsNamesInCodeSpans` and `TestRelayCancellingCheckoutCancelsItsForm`. `TestCheckoutConfirmsEachFlaggedPath` tests `Checkout.Confirm`, which the CLI still sets: unchanged |
| `internal/maku/coordination_worktrees_test.go` | The helper at `:285-310` answers `roots/list`: replace it the same way (`r.Workspace = ws`) |
| `internal/maku/schema_test.go` | Unchanged: `localEntries` still exists, with three entries |
| `internal/app/maku_mcp_test.go` | `TestMakuMCPAdvancedListsRareTools`: expect the broker's list followed by `room_checkout`, `coordination_checkout`, `coordination_open`, and without `--advanced` the broker's list alone |
| `internal/app/maku_checkout_test.go` | Unchanged unless it asserts the old fix line: update it to the new one |

- [ ] **Step 4: Rewrite `internal/humanapi/mcprelay_test.go`.** `TestMakuMCPAgainstTheBroker` drove the relay's own `start` and `answer` forms. Replace its body with the thin relay against the real handler (keep `bearerAuth` and the file's imports that are still used):

```go
// The offline proof of the thin relay: an agent on maku mcp reaches the broker's own tools, in the
// broker's order, and the relay adds only its local ones.
func TestMakuMCPAgainstTheBroker(t *testing.T) {
	e := setup(t, mcpOn, func(s *Server, _ *fanout.Hub, _ *hubView) { s.Humans = bearerAuth{} })
	relay := &maku.Relay{URL: e.ts.URL, HC: e.ts.Client(), Advanced: true,
		Token: func(context.Context) (string, error) { return "dev", nil }}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan error, 1)
	go func() { done <- relay.Serve(t.Context(), inR, outW); _ = outW.Close() }()
	sc := bufio.NewScanner(outR)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	ask := func(id int, method string, params any) map[string]any {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
		if _, err := inW.Write(append(b, '\n')); err != nil {
			t.Fatal(err)
		}
		if !sc.Scan() {
			t.Fatalf("no answer to %s: %v", method, sc.Err())
		}
		var out map[string]any
		_ = json.Unmarshal(sc.Bytes(), &out)
		return out
	}
	names := func(out map[string]any) []string {
		var got []string
		for _, raw := range out["result"].(map[string]any)["tools"].([]any) {
			got = append(got, fmt.Sprint(raw.(map[string]any)["name"]))
		}
		return got
	}

	ask(1, "initialize", map[string]any{"protocolVersion": "2025-11-25", "capabilities": map[string]any{}})
	_, direct := rpc(t, e, bearer("dev"), "tools/list", nil) // bearer: this broker reads maku's bearer (bearerAuth)
	viaRelay := names(ask(2, "tools/list", map[string]any{}))
	want := append(names(direct), "room_checkout", "coordination_checkout", "coordination_open")
	if !slices.Equal(viaRelay, want) {
		t.Fatalf("via the relay %v\nwant the broker's list, then the local tools: %v", viaRelay, want)
	}
	for _, tool := range []string{"start", "wait", "answer", "cancel"} {
		if !slices.Contains(viaRelay, tool) {
			t.Errorf("%s is not the broker's to serve: slice 4 is missing", tool)
		}
	}
	// A broker tool answers through the relay as it does directly.
	out := ask(3, "tools/call", map[string]any{"name": "inbox", "arguments": map[string]any{}})
	if out["error"] != nil || out["result"] == nil {
		t.Fatalf("inbox through the relay: %v", out)
	}
	_ = inW.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
```

Adjust the import block to what the new body uses (`bufio`, `context`, `encoding/json`, `fmt`, `io`, `net/http`, `slices`, `strings`, `testing`, `authn`, `fanout`, `maku`); delete the helpers of the old body that nothing else uses (`actLog` wiring specific to this test, `newMemHandoffStore` only if this file declared it).

- [ ] **Step 5: Let the compiler and the linter finish the list.**

```bash
go build ./... && go vet ./... && task lint
```

Expected: exit 0. `unused` names every function, constant, field or type this task left without a caller: delete each (it is in the "What goes" column, or it was used only by something that is). Never add `//nolint:unused`, and never keep a deleted tool "for later".

- [ ] **Step 6: Prove nothing of the four tools is left in the relay.**

```bash
grep -rn 'elicitation/create\|roots/list\|"tasks/get"\|startTool\|answerTool\|cancelTool\|roomWait' --include='*.go' internal/maku | grep -v _test.go
```

Expected: no output. (`elicitationModes` reads the client's declaration for `maku doctor`; it does not match these patterns.)

- [ ] **Step 7: Run the three packages.**

```bash
go test ./internal/maku/... ./internal/app/... ./internal/humanapi/... -race -count=1
```

Expected: `ok` for each.

- [ ] **Step 8: Commit.**

```bash
git add -A internal/maku internal/app internal/humanapi
git commit -m "refactor(maku): delete the relay's copies of start, wait, answer and cancel"
```

---

### Task 5: `maku setup` registers the direct connection where it is proven

What `maku setup <client>` writes today (`internal/maku/setup.go`, `Agents`), unchanged for the relay:

| Client | Through its CLI (user scope; project scope differs as shown) | Else the snippet, in | Snippet |
|---|---|---|---|
| `claude` | `claude mcp add --scope user maku -- maku mcp` (`--scope project`) | `~/.claude.json` (`.mcp.json`) | `{"mcpServers":{"maku":{"command":"maku","args":["mcp"]}}}` |
| `opencode` | `opencode mcp add --global maku -- maku mcp` (no `--global`), then setup sets `codemode` and the timeout | `~/.config/opencode/opencode.json` (`opencode.json`) | `{"mcp":{"servers":{"maku":{"type":"local","command":["maku","mcp"],"codemode":false,"timeout":{"execution":900000}}}}}` |
| `codex` | `codex mcp add maku -- maku mcp` (user only) | `~/.codex/config.toml` (`.codex/config.toml`) | `[mcp_servers.maku]`, `command = "maku"`, `args = ["mcp"]` |
| `gemini` | `gemini mcp add --scope user maku maku mcp` (`--scope project`) | `~/.gemini/settings.json` (`.gemini/settings.json`) | `{"mcpServers":{"maku":{"command":"maku","args":["mcp"]}}}` |
| `cursor` | none | `~/.cursor/mcp.json` (`.cursor/mcp.json`) | `{"mcpServers":{"maku":{"type":"stdio","command":"maku","args":["mcp"]}}}` |
| `copilot` | none | `~/.copilot/mcp-config.json` (`.github/mcp.json`) | `{"mcpServers":{"maku":{"type":"local","command":"maku","args":["mcp"],"tools":["*"]}}}` |

The direct connection, per client. **The commands are the ones check B9 copied from the spec's spike record; the two written below are this plan's expectation and are replaced by the recorded ones where they differ.** A client the record does not mark proven gets no `Direct` command and stays on the relay.

| Client | Direct command (`{MCP}` is `<rooms URL>/mcp`) | Direct snippet | Skill over MCP |
|---|---|---|---|
| `claude` | `claude mcp add --transport http --scope user --client-id {CLIENT_ID} maku {MCP}` (`--scope project`); add `--callback-port <port>` only if the record says the identity provider needs a fixed redirect port | `{"mcpServers":{"maku":{"type":"http","url":"{MCP}","oauth":{"clientId":"{CLIENT_ID}"}}}}` | yes (slice 5) |
| `opencode` | only if the record gives a CLI command (slice 3's candidate was a config entry, which `maku setup` does not write: it never edits a config it did not register); else none, and setup registers the relay | `{"mcp":{"servers":{"maku":{"type":"remote","url":"{MCP}","oauth":{"client_id":"{CLIENT_ID}"},"codemode":false}}}}` (the field names the record confirmed) | no |
| `codex`, `gemini`, `cursor`, `copilot` | none: support is unconfirmed (spec, "Facts this design rests on") | none | no |

**Files:**
- Modify: `internal/maku/setup.go` — `Agent`, the snippet constants, `Agents`, `Setup`, `Setup.Do`, `Setup.print`
- Modify: `internal/maku/config.go` — `Config`
- Modify: `internal/humanapi/rooms.go` — `writeSetup` (only if B8 found no key)
- Modify: `internal/app/maku.go` — `func (r Maku) setup`
- Test: `internal/maku/setup_test.go` (append), `internal/maku/testdata/setup/*.txt` (goldens, by flag)

**Interfaces:**
- Consumes: `Setup`, `Agent`, `Agents`, `quoted`, `skill.Install`, `Discover`.
- Produces: `Agent.Direct`, `Agent.DirectProject []string`; `Agent.DirectSnippet string`; `Agent.SkillOverMCP bool`; `Setup.Relay bool`; `Setup.MCPURL`, `Setup.MCPClientID string`; `func (s Setup) direct() bool`; `Config.MCPURL string` (`json:"mcpURL,omitempty"`) and `Config.MCPClientID string` (`json:"mcpClientID,omitempty"`).

- [ ] **Step 1: Write the failing tests.** Append to `internal/maku/setup_test.go`:

```go
// directSetup is a setup of agent against a broker that offers the direct connection.
func directSetup(t *testing.T, agent string, out *bytes.Buffer, ran *[][]string) Setup {
	t.Helper()
	return Setup{Agent: Agents[agent], Home: t.TempDir(), Dir: t.TempDir(), Cmd: "maku", Version: "v1", LookPath: found, Out: out,
		MCPURL: "https://rooms.example/mcp", MCPClientID: "maku-mcp",
		Run:     func(_ context.Context, argv []string) error { *ran = append(*ran, argv); return nil },
		Capture: func(context.Context, []string) (string, error) { return "", errors.New("no service") }}
}

// A client proven by the spike is given the broker itself: no maku in its config.
func TestSetupRegistersTheDirectConnection(t *testing.T) {
	var out bytes.Buffer
	var ran [][]string
	s := directSetup(t, "claude", &out, &ran)
	if err := s.Do(t.Context()); err != nil {
		t.Fatal(err)
	}
	want := []string{"claude", "mcp", "add", "--transport", "http", "--scope", "user", "--client-id", "maku-mcp", "maku", "https://rooms.example/mcp"}
	if len(ran) != 1 || !slices.Equal(ran[0], want) {
		t.Fatalf("ran %v\nwant %v", ran, want)
	}
	if !strings.Contains(out.String(), "registered the maku MCP server (direct") {
		t.Errorf("output does not say direct:\n%s", &out)
	}
	// Claude Code loads the skill from the broker: no copy that could lag it is written.
	if files := filesUnder(t, filepath.Join(s.Home, ".claude", "skills")); len(files) != 0 {
		t.Errorf("a skill copy was written: %v", files)
	}
	if !strings.Contains(out.String(), "loads the maku-handoff skill from the broker") {
		t.Errorf("output does not say where the skill comes from:\n%s", &out)
	}
}

func TestSetupFallsBackToTheRelay(t *testing.T) {
	for name, c := range map[string]struct {
		agent string
		edit  func(*Setup)
	}{
		"a client with no proven direct command": {"codex", func(*Setup) {}},
		"a broker that does not offer it":        {"claude", func(s *Setup) { s.MCPClientID = "" }},
		"--relay":                                {"claude", func(s *Setup) { s.Relay = true }},
		"--advanced needs the local tools":       {"claude", func(s *Setup) { s.Advanced = true }},
	} {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			var ran [][]string
			s := directSetup(t, c.agent, &out, &ran)
			c.edit(&s)
			if err := s.Do(t.Context()); err != nil {
				t.Fatal(err)
			}
			if len(ran) != 1 || !slices.Contains(ran[0], "mcp") || slices.Contains(ran[0], "--transport") || ran[0][len(ran[0])-1] == "https://rooms.example/mcp" {
				t.Fatalf("ran %v, want the relay's registration", ran)
			}
			if files := filesUnder(t, s.SkillPath()); len(files) == 0 {
				t.Error("the relay's setup writes the skill")
			}
		})
	}
}

// --print shows the direct command and its snippet, and writes nothing.
func TestSetupPrintsTheDirectConnection(t *testing.T) {
	var out bytes.Buffer
	var ran [][]string
	s := directSetup(t, "claude", &out, &ran)
	s.Print, s.Run = true, noRun(t)
	if err := s.Do(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"claude mcp add --transport http --scope user --client-id maku-mcp maku https://rooms.example/mcp",
		`"url": "https://rooms.example/mcp"`, `"clientId": "maku-mcp"`} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("--print lacks %q:\n%s", want, &out)
		}
	}
	if files := filesUnder(t, s.Home, s.Dir); len(files) != 0 {
		t.Errorf("--print wrote %v", files)
	}
}
```

- [ ] **Step 2: Run them and see them fail.**

```bash
go test ./internal/maku -run 'TestSetupRegistersTheDirectConnection|TestSetupFallsBackToTheRelay|TestSetupPrintsTheDirectConnection' -race -count=1
```

Expected: build failure, `unknown field MCPURL in struct literal of type Setup`.

- [ ] **Step 3: Implement.**

**3a. The broker's setup answer.** Nothing to do when B8 found both keys, as slice 3's plan has them. Only if one is missing: in `internal/humanapi/rooms.go`, `writeSetup`, add to the anonymous struct after `Audience`

```go
		// MCPURL and MCPClientID are the direct connection: the broker's /mcp, and the public client
		// a coding agent signs in with. Absent while human.mcp.direct.enabled is off. Additive.
		MCPURL      string `json:"mcpURL,omitempty"`
		MCPClientID string `json:"mcpClientID,omitempty"`
```

with, at the end of the composite literal, `s.PublicURL + "/mcp"` and `s.mcpClient()` when `s.mcpClient() != ""` and two empty strings otherwise (`mcpClient` is slice 3's: the `maku-mcp` client's ID while the direct connection is on, else `""`), and a case in `internal/humanapi/rooms_test.go` asserting both keys with `mcpDirectOn` and neither without.

**3b. `internal/maku/config.go`.** Add to `Config`, after `TokenURL`:

```go
	// MCPURL and MCPClientID are the direct connection as /.well-known/maku reports it: the
	// broker's /mcp, and the public client a coding agent signs in with when it connects to it
	// itself. Empty: the broker does not offer the direct connection (it is off, or the broker is
	// older), and maku setup registers maku mcp.
	MCPURL      string `json:"mcpURL,omitempty"`
	MCPClientID string `json:"mcpClientID,omitempty"`
```

`Discover` unmarshals the whole answer into `Config`, so configure saves it with no other change.

**3c. `internal/maku/setup.go`.** Add to `Agent`, after `Remove, RemoveProject`:

```go
	// Direct and DirectProject register the broker's /mcp itself, with no maku in between, through
	// the agent's CLI: {MCP} is the broker's /mcp URL and {CLIENT_ID} the public client's id. nil
	// means the direct connection is not proven for this agent: setup registers maku mcp.
	Direct, DirectProject []string
	// DirectSnippet is the direct connection's config entry, printed when the CLI is missing.
	DirectSnippet string
	// SkillOverMCP is whether the agent loads maku-handoff from the broker: a direct setup then
	// writes no copy on disk, which could only lag the broker.
	SkillOverMCP bool
```

Add the snippet constant beside `mcpServersJSON`:

```go
	// claudeDirectJSON is Claude Code's entry for a remote server with a pre-registered client.
	claudeDirectJSON = "{\n  \"mcpServers\": {\n    \"maku\": {\n      \"type\": \"http\",\n      \"url\": \"{MCP}\",\n      \"oauth\": {\"clientId\": \"{CLIENT_ID}\"}\n    }\n  }\n}\n"
```

In `Agents["claude"]`, add:

```go
		Direct:        []string{"claude", "mcp", "add", "--transport", "http", "--scope", "user", "--client-id", "{CLIENT_ID}", "maku", "{MCP}"},
		DirectProject: []string{"claude", "mcp", "add", "--transport", "http", "--scope", "project", "--client-id", "{CLIENT_ID}", "maku", "{MCP}"},
		DirectSnippet: claudeDirectJSON, SkillOverMCP: true,
```

(For `opencode`: add `Direct`, `DirectProject` and a `DirectSnippet` constant only with the command B9 recorded. Add the sources of both commands to the comment above `Agents`, as the existing entries do.)

Add to `Setup`, after `RestartService`:

```go
	// Relay registers maku mcp even where the direct connection is proven and offered (--relay).
	Relay bool
	// MCPURL and MCPClientID are the broker's direct connection: its /mcp URL, and the public
	// client's id from its setup answer. An empty id means the broker does not offer it.
	MCPURL, MCPClientID string
```

Add after `SkillPath`:

```go
// direct is whether this setup registers the broker's /mcp itself: the agent has a proven command,
// the broker offers the connection, and nothing asked for the relay. --advanced asks for it: the
// tools that work on the developer's disk live in maku mcp.
func (s Setup) direct() bool {
	return !s.Relay && !s.Advanced && s.MCPURL != "" && s.MCPClientID != "" && len(s.Agent.Direct) > 0
}

// fill replaces a direct command's or snippet's placeholders.
func (s Setup) fill(v string, quote bool) string {
	u, id := s.MCPURL, s.MCPClientID
	if quote {
		u, id = quoted(u), quoted(id)
	}
	return strings.ReplaceAll(strings.ReplaceAll(v, "{MCP}", u), "{CLIENT_ID}", id)
}
```

In `Do`, directly after the `if s.Project { argv, snippet, path = … }` block, add:

```go
	direct := s.direct()
	if direct {
		argv, snippet = a.Direct, s.fill(a.DirectSnippet, true)
		if s.Project {
			argv = a.DirectProject
		}
	}
```

In the loop that replaces `{CMD}` in `argv`, replace the body with:

```go
		if v == "{CMD}" {
			argv[i] = s.Cmd
		} else if direct {
			argv[i] = s.fill(v, false)
		}
```

Replace the skill block (from `// The skill first:` through the `installed the maku-handoff skill` print) with:

```go
	if direct && a.SkillOverMCP {
		if _, err := fmt.Fprintf(s.Out, "%s loads the maku-handoff skill from the broker: no copy is written\n", a.Name); err != nil {
			return err
		}
	} else {
		// The skill first: a failed install leaves nothing half set up, and a second run refreshes it.
		paths, err := skill.Install(s.resolve(skillDir), s.Version)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(s.Out, "installed the maku-handoff skill in %s (%d files)\n", s.resolve(skillDir), len(paths)); err != nil {
			return err
		}
	}
```

(Keep the symlink check before it, inside the `else` branch's condition: move the `os.Lstat(s.resolve(skillDir))` check into the `else`.) Where `Do` builds the success line, replace

```go
		line := "registered the maku MCP server: " + strings.Join(argv, " ")
```

with

```go
		line := "registered the maku MCP server: " + strings.Join(argv, " ")
		if direct {
			line = "registered the maku MCP server (direct, no maku in between): " + strings.Join(argv, " ") +
				"\nyour agent opens the browser to sign in on its first call"
		}
```

and guard the three OpenCode steps that follow a relay registration (`opencodeRegistered`, `opencodeCodeMode`, `opencodeService`) with `!direct` unless B9 recorded a direct OpenCode command that still needs them.

In `print`, the same choice is already made by the `argv` and `snippet` it is passed; replace its skill line so that a direct setup of a `SkillOverMCP` agent prints `setup writes no skill copy: <agent> loads maku-handoff from the broker` instead of `setup installs the maku-handoff skill in …`. Pass `direct` to `print` as a new last parameter.

**3d. `internal/app/maku.go`, `func (r Maku) setup`.** Add the flag after `restart`:

```go
	relay := fs.Bool("relay", false, "register maku mcp even where the client can connect to the broker itself")
```

add `Relay: *relay` to the `maku.Setup{…}` literal, and change the two usage strings in this function from `[--advanced] [--project] [--print] [--restart-service]` to `[--advanced] [--relay] [--project] [--print] [--restart-service]`. After the configuration is loaded (`maku.LoadJSON(cfgPath, &cfg)` succeeded or `configure` ran), and before `s.Do(ctx)` is called on the non-print path, add:

```go
	s.MCPURL, s.MCPClientID = cfg.MCPURL, cfg.MCPClientID
```

A configuration saved by an older `maku` has neither value: `maku setup` then registers the relay, and says how to get the direct connection in one line (add it to `Do`'s output when `len(a.Direct) > 0 && !s.Relay && !s.Advanced && s.MCPClientID == ""`: `to connect <agent> to the broker itself, run maku configure --url <rooms URL> again once its operator has turned the direct connection on`).

For `--print`, which returns before the configuration is loaded: move the `if s.Print { return s.Do(ctx) }` block below a best-effort load, so a configured developer sees what would really run:

```go
	cfgPath, tokPath := filepath.Join(r.Dir, "config.json"), filepath.Join(r.Dir, "token.json")
	var cfg maku.Config
	loaded := maku.LoadJSON(cfgPath, &cfg) == nil && cfg.Validate() == nil
	if loaded {
		s.MCPURL, s.MCPClientID = cfg.MCPURL, cfg.MCPClientID
	}
	if s.Print {
		return s.Do(ctx)
	}
	if !loaded {
		// … the existing promptRoomsURL / configure / LoadJSON block, unchanged, then:
		s.MCPURL, s.MCPClientID = cfg.MCPURL, cfg.MCPClientID
	}
```

A direct setup still runs `login` and `doctor --client` as today: `maku`'s own commands (`maku status`, `maku checkout`) need the developer's `maku` token whatever the agent uses.

- [ ] **Step 4: Run the tests, then regenerate the goldens.**

```bash
go test ./internal/maku -run 'TestSetup' -race -count=1
```

Expected: the three new tests PASS; `TestSetupPrintGolden` PASS unchanged (its `Setup` has no `MCPClientID`, so it prints the relay). If a golden differs only by the reworded skill line, regenerate and read the diff:

```bash
go test ./internal/maku -run TestSetupPrintGolden -update-golden && git diff --stat internal/maku/testdata/setup
```

- [ ] **Step 5: Run the app's setup tests.**

```bash
go test ./internal/app -run 'Setup|Onboarding|Help|Completion' -race -count=1
```

Expected: PASS. `maku completion` is generated from the help text, so `--relay` completes once Task 6 adds it there; if a completion test lists `setup`'s flags, add `--relay` to its expectation in Task 6.

- [ ] **Step 6: Commit.**

```bash
git add internal/maku/setup.go internal/maku/config.go internal/maku/setup_test.go internal/maku/testdata/setup internal/app/maku.go internal/humanapi/rooms.go
git add -u internal/humanapi
git commit -m "feat(maku): setup registers the direct connection where it is proven"
```

---

### Task 6: The usage text

**Files:**
- Modify: `internal/app/maku.go` — `makuUsage` (`:125`, `:187-188`, `:191-193`), the comment at `:697`
- Test: `internal/app/maku_help_test.go` (append)

- [ ] **Step 1: Write the failing test.** Append to `internal/app/maku_help_test.go`:

```go
// The help names the skill by its name, and says what mcp and setup do since the broker serves the
// developer loop itself.
func TestUsageNamesTheSkillAndTheThinRelay(t *testing.T) {
	for _, stale := range []string{"factory-handoff", "Maku's six tools on stdio"} {
		if strings.Contains(makuUsage, stale) {
			t.Errorf("the usage still says %q", stale)
		}
	}
	for _, want := range []string{
		"write the maku-handoff Agent Skill",
		"relay a coding agent's MCP messages to the broker on stdio",
		"[--advanced] [--relay] [--project] [--print] [--restart-service]",
	} {
		if !strings.Contains(makuUsage, want) {
			t.Errorf("the usage lacks %q", want)
		}
	}
}
```

- [ ] **Step 2: Run it and see it fail.**

```bash
go test ./internal/app -run TestUsageNamesTheSkillAndTheThinRelay -race -count=1
```

Expected: FAIL: `the usage still says "factory-handoff"`, `the usage still says "Maku's six tools on stdio"`.

- [ ] **Step 3: Edit `makuUsage`.** Replace

```text
  skill install [--dir .agents/skills]   write the factory-handoff Agent Skill for local coding agents
```

with

```text
  skill install [--dir .agents/skills]   write the maku-handoff Agent Skill for local coding agents
```

Replace

```text
  mcp [--advanced]                Maku's six tools on stdio, for a local coding agent (maku setup registers it);
                                  --advanced also lists the rare tools
```

with

```text
  mcp [--advanced]                relay a coding agent's MCP messages to the broker on stdio, for an agent that
                                  cannot connect to it itself; --advanced also lists the tools that work on
                                  this machine (room_checkout, coordination_checkout, coordination_open)
```

Replace

```text
  setup <claude|opencode|codex|gemini|cursor|copilot> [--advanced] [--project] [--print] [--restart-service]
                                  configure, sign in, register maku mcp as maku, install maku-handoff and /maku,
                                  and run doctor --client, skipping what is already done; --print writes nothing
```

with

```text
  setup <claude|opencode|codex|gemini|cursor|copilot> [--advanced] [--relay] [--project] [--print] [--restart-service]
                                  configure, sign in, register the maku MCP server (the broker itself where the
                                  client can connect to it, else maku mcp; --relay or --advanced force maku mcp),
                                  install maku-handoff and /maku, and run doctor --client, skipping what is
                                  already done; --print writes nothing
```

Replace the comment `// skill installs the factory-handoff Agent Skill; it needs no configuration or login.` with `// skill installs the maku-handoff Agent Skill; it needs no configuration or login.`

- [ ] **Step 4: Run the app's help and completion tests.**

```bash
go test ./internal/app -run 'Usage|Help|Completion' -race -count=1
```

Expected: PASS. A completion or per-command help test that pins the old `mcp` or `setup` lines fails with the old text in its message: update its expectation to the new lines.

- [ ] **Step 5: Commit.**

```bash
git add internal/app/maku.go internal/app/maku_help_test.go
git add -u internal/app
git commit -m "fix(maku): the usage names maku-handoff and the thin relay"
```

---

### Task 7: The embedded skill and the `/maku` command

The skill is read by an agent that may have no `maku` at all (it loaded the skill from the broker), so it must not require the binary, and it must send the agent where D4 sends it for the repository. Slice 4 changed the broker's instructions and the `handoff` prompt for D4; `internal/humanapi/mcpprompts_test.go` holds the prompt and the skill to the same rules, so read what slice 4 left before editing:

```bash
git log --oneline -5 -- internal/maku/skill/maku-handoff/SKILL.md internal/humanapi/mcpprompts.go
grep -n 'repository' internal/humanapi/mcpprompts.go internal/humanapi/mcp.go | head
```

**Files:**
- Modify: `internal/maku/skill/maku-handoff/SKILL.md`
- Modify: `internal/maku/skill/commands/maku.md`
- Test: `internal/maku/skill/skill_test.go`

- [ ] **Step 1: Write the failing test.** Append to `internal/maku/skill/skill_test.go`:

```go
// The skill reaches an agent that connected to the broker with no maku installed: it requires only
// the MCP server, names the repository as an argument the agent passes, and keeps maku for the
// tools that work on the developer's disk.
func TestTheSkillNeedsNoBinary(t *testing.T) {
	text := SkillText(t)
	fm := frontMatter(t, []byte(text))
	compat, _ := fm["compatibility"].(string)
	if strings.Contains(compat, "maku (logged in) on PATH") || !strings.Contains(compat, "maku MCP server") {
		t.Errorf("compatibility = %q", compat)
	}
	flat := strings.Join(strings.Fields(text), " ")
	for _, want := range []string{
		"pass `repository` (`owner/name`)",                    // D4: an argument, never read by a relay
		"No `maku` on this machine is needed",                 // the direct connection
		"`room_checkout` and `coordination_checkout` need it", // what the binary is still for
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("SKILL.md lacks %q", want)
		}
	}
	for _, stale := range []string{"maku reads the repository from the workspace", "is the whole setup"} {
		if strings.Contains(flat, stale) {
			t.Errorf("SKILL.md still says %q", stale)
		}
	}
}
```

- [ ] **Step 2: Run it and see it fail.**

```bash
go test ./internal/maku/skill -run TestTheSkillNeedsNoBinary -race -count=1
```

Expected: FAIL: `compatibility = "Requires gh (authenticated) and maku (logged in) on PATH"` and the three missing sentences. (If slice 4 already replaced the workspace sentence, only the other assertions fail.)

- [ ] **Step 3: Edit `SKILL.md`.** Front matter: replace the `compatibility` line with

```yaml
compatibility: Requires the maku MCP server (the broker itself, or maku mcp). gh and maku are optional, for the shell fallback and the local checkout tools
```

Body, section "Hand work over", item 1: replace

```markdown
   word as `text`, and no other argument: never reword or shorten them. Read no file and run no
   command first, git included: maku reads the repository from the workspace. Pass `repository`
   (`owner/name`) only when the developer named one. Never write the plan yourself.
```

with the sentence slice 4 put in the `handoff` prompt for the repository, in the skill's voice. If slice 4 left the prompt saying to read it from the remote, the text is:

```markdown
   word as `text`: never reword or shorten them. Read no file first. Also pass `repository`
   (`owner/name`): the one the developer named, else the one `git remote get-url origin` prints
   in the workspace. Never write the plan yourself.
```

Section "Answer": replace its paragraph with

```markdown
When a task needs an answer, call `answer` with the task. A client with forms shows the question,
its recommendation and the change; otherwise `answer` returns the question as text: ask the
developer, then call `answer` again with their words exactly as they typed them. With no open
question, `answer` with `text` leaves a note for the task's next run.
```

Section "Follow it": replace `Call it again when it times out.` with `When it returns without a change, its ` + "`next`" + ` says to call it again: do.`

Replace the whole section "Set up (first run)" with

```markdown
## Where the tools come from

No `maku` on this machine is needed: the tools above are the broker's, reached directly or through
`maku mcp`. The binary adds the tools that work on the developer's disk: `room_checkout` and
`coordination_checkout` need it (`maku setup <client> --advanced`). When a call answers
`broker_too_old` or `not_logged_in`, show the line as it is: it names the fix.
```

Keep the file at 94 lines or fewer (`TestTheSkillStaysShort`).

- [ ] **Step 4: Bring the older tests of the two texts in line with D4.** In `internal/maku/skill/skill_test.go`:

- `TestTheHandoffRulesAreSaidPlainly`: delete the three entries `"no other argument"`, `"read no file", "run no command first, git included", "maku reads the repository from the workspace",` and add `"read no file first"` and "pass `repository`" (as a Go string: ``"pass `repository`"``).
- Delete `TestTheHandoffSendsNoOneToGitOrTheFiles` and its comment: D4 reverses the rule it pinned (the agent reads the repository from its own git; the relay no longer does). Keep the `"the paths you read"` check by moving that one string into `TestTheHandoffRulesAreSaidPlainly` as a forbidden phrase:

```go
			if strings.Contains(flat, "the paths you read") {
				t.Errorf("%s still says %q", name, "the paths you read")
			}
```

In `internal/maku/skill/commands/maku.md`, `handoff [what]`: replace

```markdown
  (default: the work just discussed) and no other argument; never reword or shorten them. Load no
  skill, read no file and run no command first, git included: maku reads the repository from the
  workspace. Then do what each result's `next` says, and never show `next` itself:
```

with

```markdown
  (default: the work just discussed); never reword or shorten them. Load no skill and read no file
  first. Also pass `repository` (`owner/name`): the one the developer named, else the one
  `git remote get-url origin` prints. Then do what each result's `next` says, and never show
  `next` itself:
```

Keep the file at 30 lines or fewer.

- [ ] **Step 5: Run the skill's tests and the broker's prompt tests, which read the skill.**

```bash
go test ./internal/maku/skill ./internal/humanapi -run 'Skill|Handoff|Prompt|Instructions' -race -count=1
```

Expected: PASS. A failure in `internal/humanapi/mcpprompts_test.go` names the sentence where the skill and the prompt now differ: make the skill say what the prompt says (the prompt is slice 4's, already proven live), not the reverse.

- [ ] **Step 6: Commit.**

```bash
git add internal/maku/skill
git commit -m "docs(skill): maku-handoff needs no maku binary"
```

---

### Task 8: The docs

**Files:**
- Modify: `website/content/docs/use/cli.md`
- Modify: `website/content/docs/reference/api.md`
- Modify: `website/content/docs/reference/metrics.md`
- Modify: `website/content/docs/operate/upgrading.md`
- Modify: `website/content/docs/status.md`

Read `website/content/docs/contributing/` for the site's style page first if one exists (`ls website/content/docs/contributing`), and write for a reader who was not there.

- [ ] **Step 1: `use/cli.md`.**

1. "Configure and sign in", the bullet that starts `` `maku setup <client>` runs in order ``: replace `registering `maku mcp` as the `maku` MCP server` with `registering the `maku` MCP server (the broker itself for a client that can connect to it, else `maku mcp`; `--relay` or `--advanced` force `maku mcp`)`. Do the same in the `setup` row of the commands table, and add `[--relay]` to its signature.
2. The `mcp [--advanced]` row of the commands table: replace its description with `Relays a coding agent's MCP messages to the broker on stdio, for an agent that cannot connect to it itself; `--advanced` also lists the tools that work on this machine ([below](#the-mcp-server))`.
3. Section `## The MCP server`: replace its opening (the paragraph, the `claude mcp add` block and the first bullet) with:

````markdown
The MCP server is the broker's: `POST /mcp` serves every tool below. A coding agent reaches it one
of two ways.

| Way | When | What the agent is given |
|---|---|---|
| Direct | The broker's operator turned the direct connection on, and the agent can sign in to a remote server with a client ID it is given | The broker's `/mcp` URL and one client ID; the agent opens the browser to sign in. No `maku` is needed |
| Through `maku mcp` | Any other agent, or when you want the tools that work on your machine | `maku mcp`, a stdio server that forwards every message to `/mcp` with your `maku login` token |

`maku setup <client>` picks the first where it applies. To register by hand:

```bash
claude mcp add --transport http --scope user --client-id <client id> maku https://rooms.<domain>/mcp   # direct
claude mcp add --scope user maku -- maku mcp                                                            # through maku mcp
```

The room list's setup view shows the command for your broker, with its client ID.

- The broker's operator turns `/mcp` on (`human.mcp.enabled`) and, for the direct connection, `human.mcp.direct.enabled`. Off, a call through `maku mcp` answers `mcp_off`.
- `maku mcp` adds nothing to the broker's tools but `room_checkout`, `coordination_checkout` and `coordination_open`, which it lists with `--advanced`. It sends your agent no request of its own.
- **`maku` and the broker are released together.** A `maku mcp` newer than its broker answers `start`, `wait`, `answer` and `cancel` with `broker_too_old`: the broker does not serve them yet, and `maku mcp` no longer does. Upgrade the broker first, or keep the `maku` of the broker's release.
````

4. The tool table under it: change the `Where` column of `start`, `wait`, `answer` and `cancel` from `local` to `broker`, and rewrite those four rows' last column from slice 4's `reference/api.md` rows for the same tools (one sentence each: what it does, and that the developer's form or text answer, never the agent, confirms). Delete the two long bullets `**`start {id, workflow?}` and its form.**` and `**`answer {task, text?}` and its form.**` and replace them with one line: `` `start`, `answer` and `cancel` ask the developer before anything is written: in a form where the agent shows forms, else as text the agent relays ([the reference]({{< relref "/docs/reference/api.md#post-mcp" >}})). ``
5. The bullet `**Task references.**`: replace `` `maku mcp` resolves it through the room list `` with `the broker resolves it through your room list`.
6. The bullet `**`--advanced`.**`: replace it with

```markdown
- **`--advanced`.** `maku setup <client> --advanced` registers `maku mcp --advanced`, which lists three more tools after the broker's:
  - `room_checkout {room}` is `maku checkout` for your agent, in the directory `maku mcp` was started in. A branch that changes files which run code is refused: run `maku checkout <room>` in a terminal, which asks you.
  - `coordination_checkout {parent, workspaces?}` is `maku coordination checkout` for your agent, with the same refusal.
  - `coordination_open {confirmation}` stores a `coordination_plan` result as its parent's draft, as you. It confirms nothing.
```

7. The last bullet of the list (`Every request reads `token.json`…`): prefix it with `Through `maku mcp`, `.
8. Section `## The maku-handoff skill`: replace the sentence that starts `It works MCP first. With the `maku` MCP server registered` with `It works MCP first. With the `maku` MCP server registered, it uses the broker's tools (`handoff`, `start`, `inbox`, `task`, `wait`, `answer`, `cancel`) and shows each tool's text as it is.` The paragraph slice 5 added about loading the skill from the broker stays.
9. Section `## Troubleshooting`, add two rows to the table:

```markdown
| `broker_too_old` from `start`, `wait`, `answer` or `cancel` | `maku mcp` is newer than the broker, which does not serve those tools yet | upgrade the broker, or install the `maku` of the broker's release |
| the agent has no Maku tools after a direct setup | the agent did not finish signing in, or the broker's direct connection is off | sign in when the agent opens the browser; else `maku setup <client> --relay` |
```

- [ ] **Step 2: `reference/api.md`, section `### POST /mcp`.**

1. The routes table row `` | `POST /mcp` | The [MCP server](#post-mcp) `maku mcp` relays, … `` : replace `` `maku mcp` relays `` with `a coding agent reaches, directly or through `maku mcp``.
2. The sentence listing the methods (2026-12-03: "It serves `initialize` (…), `ping`, `tools/list`, `tools/call`, `tasks/get` and `tasks/result`; any other method is `-32601`"; slices 2, 4 and 5 extended it): make sure the list names **`prompts/list` and `prompts/get`**, which the code has served since the prompts shipped and the sentence never named. The full list after this slice, in the order of `mcp.go`'s switch, is: `initialize`, `server/discover`, `ping`, `tools/list`, `tools/call`, `prompts/list`, `prompts/get`, `skills/list`, `skills/get`, `resources/list`, `resources/templates/list`, `resources/read`, `tasks/get`, `tasks/result`, plus the task methods slice 4 added (read them from the switch: `grep -n 'case "' internal/humanapi/mcp.go`). Write the sentence from that grep, not from this list.
3. Delete the paragraph `` `start`, `wait` and `answer` are `maku mcp`'s own tools: it serves them on the developer's machine, and the broker lists none of them. … `` and the three-row table under it whose `Where` column says `maku mcp` (slice 4 added the four tools' rows to the main table; if it did not delete these, they now contradict it).
4. Replace `` `maku mcp --advanced` also lists `room_checkout`, `coordination_checkout` and `coordination_open`, which stay on the developer's machine, and the broker's `room_tail` and `room_fork` (below). `` with `` `maku mcp --advanced` also lists `room_checkout`, `coordination_checkout` and `coordination_open`, which it serves on the developer's machine; it changes nothing else in the broker's list. ``
5. The `tasks/result` row of the `room_tail` task table: delete its last sentence `` `maku mcp` polls `tasks/get` and blocks for its client ``. Then write the row's "does not block" sentence from what B7 found: if `tasks/result` still answers `-32600 task_working` for a working task, keep that and add `A client polls `tasks/get` until the task is terminal`; if slice 4 made it block, describe what it does now.
6. The paragraph that starts `No tool approves, steers or stops`: replace `which `maku mcp` offers where` with `which the broker offers where`, and `with the developer's own `gh`` according to what slice 4's `start` does now (read its row in the main table and say the same thing).

- [ ] **Step 3: `reference/metrics.md`.** In the row of `maku_rooms_human_mcp_calls_total`, append to the description: `` Superseded by `maku_mcp_calls_total{server="human"}`, which also carries `client` and `generation`: it is still served, for the last minor release. Move dashboards and alerts to the new series before upgrading past it. `` Do not remove the row: later task L1 does.

- [ ] **Step 4: `operate/upgrading.md`.** Add a section in the page's existing shape (read its headings first: `grep -n '^## \|^### ' website/content/docs/operate/upgrading.md`), titled `### `maku mcp` no longer serves `start`, `wait`, `answer` and `cancel``:

```markdown
From this release the broker serves `start`, `wait`, `answer` and `cancel` on `/mcp`, and `maku mcp`
forwards them. Upgrade in this order:

| Step | Why |
|---|---|
| 1. The broker | An older `maku mcp` keeps working against it: it still serves its own four tools, through the broker's unlisted `handoff_check`, `task_note` and `task_cancel`, which stay for one more minor release |
| 2. Each developer's `maku` | A newer `maku mcp` against an older broker answers those four tools with `broker_too_old` |
| 3. Optional: `maku setup <client>` again | Registers the broker itself for a client that can connect to it, once `human.mcp.direct.enabled` is on |

What changes for a developer on `maku mcp`:

| Before | Now |
|---|---|
| `room_checkout` and `coordination_checkout` asked in a form before files that run code | They refuse and name the terminal command (`maku checkout <room>`), which asks |
| `handoff` took the repository from the workspace | The agent passes `repository`; the skill and the prompt tell it how |
| `maku mcp` waited for `tasks/result` | The agent follows its own task |
| `maku_rooms_human_mcp_calls_total` | Still served for this release; `maku_mcp_calls_total{server="human"}` replaces it |
```

- [ ] **Step 5: `status.md`.** Add one row, in the shape of its neighbours and without `state="live"` (the acceptance has not been run), after the row titled ``Local pre-push policy check (`maku policy check` + MCP)``:

```markdown
{{< status-row title="Direct MCP connection (no `maku` binary)" tag="DevEx" >}}
A coding agent is given the broker's `/mcp` URL and one client ID, signs in through the browser, and gets `start`, `wait`, `answer`, `cancel`, `task`, `inbox` and `handoff` from the broker, on MCP 2025-11-25 and 2026-07-28. `maku mcp` is a pass-through for the other agents. Off by default (`human.mcp.direct.enabled`). Proven offline and by the conformance suite; the live acceptance with Claude Code and OpenCode on a local k3d factory is the runbook's.
{{< status-refs >}}[CLI & MCP]({{< relref "/docs/use/cli.md#the-mcp-server" >}}) · [Acceptance runbook]({{< relref "/docs/contributing/direct-mcp-acceptance.md" >}}){{< /status-refs >}}
{{< /status-row >}}
```

(The `relref` to the runbook resolves once Task 9 creates the page: do Task 9 before running `task docs`, or commit the two together.)

- [ ] **Step 6: Commit** (after Task 9 Step 3 passes, since the status row links the runbook).

```bash
git add website/content/docs/use/cli.md website/content/docs/reference/api.md website/content/docs/reference/metrics.md website/content/docs/operate/upgrading.md website/content/docs/status.md
git commit -m "docs: the broker serves the developer loop, maku mcp relays it"
```

---

### Task 9: The acceptance runbook

**Files:**
- Create: `website/content/docs/contributing/direct-mcp-acceptance.md`
- Modify: `website/content/docs/contributing/_index.md` (one table row)

- [ ] **Step 1: Create the page.** Replace its two plan-time references, `<the command B10 found>` (the command that stands up the k3d factory with sign-in) and `<the setting B12 found, if any, for skills over MCP>` (delete that sentence if Claude Code needs none), with what Task 1 recorded. The other angle-bracket values (`<domain>`, `<namespace>`, `<ROOMS>`, `<MCP_CLIENT_ID>`) are the reader's to fill and stay. Use the label names B11 found if they differ.

````markdown
---
title: "Direct MCP acceptance"
weight: 40
description: "With no maku binary on PATH, Claude Code and then OpenCode each add the broker as an MCP server, sign in, hand off a small task, answer one planner question and follow the task to its result, on a local k3d factory."
diataxis: how-to
---

This runbook proves the direct MCP connection end to end on a local k3d factory: **with no `maku`
binary on PATH**, Claude Code and then OpenCode each add the broker as an MCP server, sign in, hand
off a small task, answer one planner question, and follow the task to its result. Claude Code must
take the task and form paths; OpenCode the bounded-wait path. It is run by hand, once per release
that changes `/mcp`, and its filled results table is committed.

```mermaid
flowchart LR
  A["Add the server<br/>URL + client ID"] --> S["Sign in<br/>browser, PKCE"]
  S --> H["handoff<br/>one planner question"]
  H --> Q["Answer the question<br/>form, or text"]
  Q --> ST["start<br/>the developer confirms"]
  ST --> W["wait<br/>task, or bounded"]
  W --> R["Result<br/>pull request and verdict"]
```

## Before you start

| Need | Detail |
|---|---|
| A k3d factory with sign-in | The local install whose broker runs in `oidc` mode with an identity provider, the `maku-mcp` public client, and the route that sends `/mcp` straight to the broker. `task demo` is not enough: its broker runs in `local` mode, with no identity provider and no token |
| The direct connection on | `human.mcp.enabled: true` and `human.mcp.direct.enabled: true` in the broker's values |
| A repository the factory serves | A public repository you own, with a planner (`human.intake.plan.enabled`) that asks at least one question for the task below |
| Claude Code and OpenCode | Their current releases, signed in to a model. Note both versions in the results |
| No `maku` | See the first check |

## Stand up and check the broker

1. Stand up the factory: `<the command B10 found>` (the k3d identity leg, `task chart:identity:k3d`, with what Task 1 found missing added). Export its rooms URL: `export ROOMS=https://rooms.<domain>`.
2. Open a shell without `maku`. This must print nothing:

   ```bash
   command -v maku
   ```

   If it prints a path, remove that directory from this shell's `PATH` (`PATH=$(printf %s "$PATH" | tr ':' '\n' | grep -vx "$(dirname "$(command -v maku)")" | paste -sd:)`) and check again. Do not change `HOME`.
3. The broker publishes where to sign in, with no token:

   ```bash
   curl -fsS "$ROOMS/.well-known/oauth-protected-resource" | jq '{resource, authorization_servers}'
   ```

   Expected: the broker's resource identifier and one authorization server, the identity provider.
4. An anonymous call is challenged, not redirected:

   ```bash
   curl -s -o /dev/null -D - -X POST "$ROOMS/mcp" -H 'Content-Type: application/json' \
     -d '{"jsonrpc":"2.0","id":1,"method":"ping"}' | grep -iE '^HTTP|^www-authenticate'
   ```

   Expected: `401` and `WWW-Authenticate: Bearer resource_metadata="…"`. A `302` to the identity provider means `/mcp` still passes oauth2-proxy.
5. Note the client ID from the room list's setup view: `export MCP_CLIENT_ID=<its value>`.
6. In a second terminal, forward the broker's metrics: `kubectl -n <namespace> port-forward deploy/maku-broker 9090:9090`. The checks below read `curl -s localhost:9090/metrics`.

## The task

Use the same small task for both clients, in a clone of the served repository:

> Fix the dead link to the contributing guide in README.md.

It is small enough to end in one run, and vague enough that the planner asks one question (which
link, or what the acceptance check is).

## Claude Code: the task and form paths

1. Add the server (the command the room list's setup view shows):

   ```bash
   claude mcp add --transport http --scope user --client-id "$MCP_CLIENT_ID" maku "$ROOMS/mcp"
   ```

2. Start `claude` in the clone. `<the setting B12 found, if any, for skills over MCP>`. Run `/mcp`, pick `maku`, and sign in in the browser it opens.
3. Ask: `Hand this to Maku: fix the dead link to the contributing guide in README.md`.
4. The planner's question appears **as a form**. Answer it in the form.
5. `start` asks for your confirmation **in a form**. Confirm.
6. Claude Code follows the task with `wait` **in a background task**. Let it run until it reports the pull request, then the end.
7. Ask: `What is Maku doing on that task?` It answers from `task`, with the pull request and the merge gate's verdict.

## OpenCode: the bounded-wait path

1. Add the server to `opencode.json` in the clone (OpenCode's `mcp add` registers local servers; a remote one is a config entry):

   ```json
   {"mcp": {"servers": {"maku": {"type": "remote", "url": "<ROOMS>/mcp", "oauth": {"client_id": "<MCP_CLIENT_ID>"}, "codemode": false}}}}
   ```

2. Run `opencode mcp auth maku` (or start `opencode` and accept its sign-in prompt), and sign in in the browser.
3. Ask: `Hand this to Maku: fix the dead link to the contributing guide in README.md`.
4. The planner's question arrives as text, or as a form OpenCode may not render. If nothing is shown within a minute, the next call returns the question as text: answer it in the chat.
5. Confirm `start` the way it asks (a form if rendered, else the text it returns).
6. OpenCode calls `wait`, which returns **within 50 seconds** with the state and a next step that says to call `wait` again. Let it loop until it reports the pull request, then the end.
7. Ask: `What is Maku doing on that task?`

## What to check, and where

| # | Check | How |
|---|---|---|
| 1 | No `maku` ran | `command -v maku` prints nothing in the agent's shell; `pgrep -x maku` prints nothing during the run |
| 2 | The client and the generation | `curl -s localhost:9090/metrics \| grep 'maku_mcp_calls_total{' \| grep 'server="human"'`: series with `client="claude-code"`, then `client="opencode"`, each with `generation="modern"` (2026-07-28) or `"legacy"` |
| 3 | Signed in as the direct client | The room's first event of the task names your user; `maku_rooms_rejected_actions_total{reason="mcp_needs_maku"}` did not move |
| 4 | The tools came from the broker | `maku_mcp_calls_total{tool="start",outcome="ok"}`, `{tool="wait",…}`, `{tool="answer",…}` each moved, per client |
| 5 | The skill came from the broker (Claude Code) | Claude Code lists `maku-handoff` from the `maku` server; no `~/.claude/skills/maku-handoff` exists |
| 6 | The question: form or text | `maku_mcp_questions_total{mode="form",outcome="answered"}` moved for Claude Code; `{mode="text",…}` (or `{mode="form",outcome="abandoned"}` then text) for OpenCode. The room shows the answer's source: `form` for Claude Code, `relayed` for OpenCode |
| 7 | The wait: task or bounded | `maku_mcp_waits_total{mode="task"}` moved for Claude Code; `{mode="bounded"}` for OpenCode, with no `wait` call longer than 50 s in `maku_mcp_call_duration_seconds` |
| 8 | No approval over MCP | Any approval in the run appeared as a link to the room page; `maku_rooms_rejected_actions_total{reason="mcp_no_approval"}` is 0 unless you tried one on purpose |
| 9 | The result | The task ended; its pull request exists; `task` shows the merge gate's verdict |

## Results

Copy this table into the acceptance ledger under `docs/superpowers/plans/` (named for the day of
the run), fill it, and commit it. Write `pass`, or what happened instead, and paste the metric line
or the room URL that shows it.

| Step | Expected | Claude Code | OpenCode |
|---|---|---|---|
| Client version | noted | | |
| Broker version, chart values | noted | | |
| `command -v maku` prints nothing | yes | | |
| Server added with the URL and the client ID | listed as `maku` | | |
| Signed in through the browser | tools listed | | |
| Protocol generation used (`generation` label) | Claude Code: `modern` (2026-07-28); OpenCode: noted | | |
| `maku-handoff` loaded from the broker | Claude Code: yes. OpenCode: not expected | | n/a |
| `handoff` returned one planner question | yes | | |
| The question arrived as | Claude Code: a form. OpenCode: text | | |
| Answer recorded with source | Claude Code: `form`. OpenCode: `relayed` | | |
| `start` confirmed by the developer | issue filed, task started | | |
| `wait` ran as | Claude Code: a task. OpenCode: bounded, each call under 50 s | | |
| Followed to the pull request | yes | | |
| Followed to the end | task ended, verdict shown | | |
| No approval taken over MCP | link only | | |
| Deviations and fixes | none | | |

A row that is not `pass` blocks the release note that calls the direct connection proven; file what
happened as an issue and link it in the row.

## Clean up

Remove the server from each client (`claude mcp remove --scope user maku`; delete the `maku` entry
from `opencode.json`), then tear the factory down with the command that stood it up.
````

- [ ] **Step 2: Add the page to `website/content/docs/contributing/_index.md`.** In its table of pages, after the row of the stubbed spec-intake functional test, add:

```markdown
| [Direct MCP acceptance]({{< relref "/docs/contributing/direct-mcp-acceptance.md" >}}) | Proving the direct connection by hand: Claude Code and OpenCode, with no `maku` binary, on a local k3d factory |
```

- [ ] **Step 3: Run the docs gates.**

```bash
task docs
```

Expected: exit 0. The page must not name a decision id or a cluster; a status word (`Planned`, `not built`, `in review`) outside code fails `hack/docs.sh`: reword it.

- [ ] **Step 4: Check both clients' steps against the spike record** (B9). If the record's command or config differs from the page's (Claude Code: `claude mcp add --transport http --scope user --client-id …`, signing in from `/mcp`; OpenCode: `mcp.servers.maku` with `type: remote` and `oauth.client_id`, then `opencode mcp auth maku`), write the recorded one, with any `--callback-port` or `scope` it needed.

- [ ] **Step 5: Commit**, then commit Task 8's docs (its Step 6).

```bash
git add website/content/docs/contributing/direct-mcp-acceptance.md website/content/docs/contributing/_index.md
git commit -m "docs(contributing): the direct MCP acceptance runbook"
```

---

### Task 10: The gate

- [ ] **Step 1: Run the whole gate.**

```bash
mise trust && task check
```

Expected: exit 0. What this slice most often trips:

| Step | Failure | Fix |
|---|---|---|
| `lint` | `unused` names a leftover of the four tools | delete it (Task 4 Step 5) |
| `lint` | `gofmt` on a test table | `gofmt -w` the file |
| `test` | a `humanapi` or `app` test still drives the relay's forms | it tests deleted behaviour: delete it, or point it at the broker's tool |
| `docs` | a dead anchor in `cli.md` or `api.md` | a heading this slice renamed; fix the link |
| `names` | `factory-handoff` in a new line | it may only remain where the docs tell a developer to delete an old copy |
| `ui:check` | untouched by this slice | if it fails, `main` moved: rebase |

- [ ] **Step 2: Run the conformance task** slice 2 added (`grep -n 'conformance' taskfile.yaml`), for both generations.

Expected: exit 0: this slice did not change the broker's wire.

- [ ] **Step 3: Check the binary by hand, once.**

```bash
go run ./cmd/maku help | grep -n 'maku-handoff\|relay a coding agent'
go run ./cmd/maku setup claude --print | head -20
```

Expected: the two new usage lines; the print shows the relay's registration when no configuration is saved, and the direct command when the saved configuration carries a client ID.

- [ ] **Step 4: Push and open the pull request** with the title `feat(maku)!: maku mcp is a pass-through; setup defaults to the direct connection`. In the body: what was deleted (the list of Task 4), the older-broker rule, the two behaviour changes a relay user sees (no form on the checkout tools, the repository as an argument), the keep-or-remove table with the `coordination_open` follow-up for the owner, the gate's exit code, and that the acceptance runbook has **not** been run yet. Do not run the runbook as part of this pull request: it needs the live k3d factory and two interactive agents.

---

## Later, one minor release after this slice ships (separate pull requests — do not build with Tasks 1–10)

These two removals are owed by this slice and must not ship with it: an operator's dashboards, and a `maku` one release older, still depend on what they remove. Do them only once a minor release carrying Tasks 1–10 has been tagged, and say which release in each pull request.

### Task L1 (later): Remove `maku_rooms_human_mcp_calls_total`

**Files:**
- Modify: `internal/metrics/metrics.go` (`MCPCalls` field, `:191-193` on 2026-12-03, and its `meter.Int64Counter("rooms_human_mcp_calls_total", …)`, `:324`)
- Modify: `internal/metrics/metrics_test.go` (`:62`, `:91`)
- Modify: `internal/humanapi/mcp.go` (`mcpCounted` and its callers in `writeTool`, `mcptasks.go`, `startrun.go`)
- Modify: `website/content/docs/reference/metrics.md`, `website/content/docs/reference/api.md`, `website/content/docs/operate/upgrading.md`

- [ ] **Step 1: Confirm the gate condition.** `git tag --sort=-creatordate | head -3` shows a release that contains this slice, and the ai-native-ref dashboards and alerts read `maku_mcp_calls_total` (ask the owner; the dashboards are the ai-native-ref observability design's). Stop if either is not true.

- [ ] **Step 2: Write the failing test.** In `internal/metrics/metrics_test.go`, replace the two lines that add to and expect `maku_rooms_human_mcp_calls_total` with an assertion that the scrape does **not** contain it:

```go
	if strings.Contains(page, "maku_rooms_human_mcp_calls_total") {
		t.Error("maku_rooms_human_mcp_calls_total was removed one minor release after maku_mcp_calls_total replaced it")
	}
```

(`page` is the variable that test already holds the scrape in; use its name.)

- [ ] **Step 3: Run it and see it fail to build** (`s.MCPCalls` is still referenced by the deleted `Add` line's neighbours), then remove: the `MCPCalls` field and its instrument in `internal/metrics/metrics.go`; `func (s *Server) mcpCounted` in `internal/humanapi/mcp.go` and every call to it (`grep -rn 'mcpCounted' internal/humanapi`), leaving slice 1's `maku_mcp_calls_total` as the only count of a tool call; any `humanapi` test that scrapes the old name (`grep -rn 'human_mcp_calls_total' internal`), pointed at the new series with the same expectation.

- [ ] **Step 4: Docs.** Delete the row of `maku_rooms_human_mcp_calls_total` in `reference/metrics.md`; replace its two mentions in `reference/api.md` (`grep -n 'human_mcp_calls_total' website/content/docs/reference/api.md`) with `maku_mcp_calls_total{server="human", tool, outcome, client, generation}`; add to `operate/upgrading.md`, under the release's heading: `` `maku_rooms_human_mcp_calls_total` is removed: read `maku_mcp_calls_total{server="human"}`. ``

- [ ] **Step 5: Run `task check`** (exit 0) **and commit.**

```bash
git add -u internal website
git commit -m "feat(metrics)!: remove maku_rooms_human_mcp_calls_total"
```

### Task L2 (later): Remove the broker's unlisted `handoff_check`, `task_note` and `task_cancel` tools

Only the relay of the release before this slice calls them over MCP (`internal/humanapi/mcp.go`, the `switch` in `mcpCall`: `case c.Name == "handoff_check":`, `"task_note"`, `"task_cancel"`).

- [ ] **Step 1: Confirm no supported caller is left.** `grep -rn '"handoff_check"\|"task_note"\|"task_cancel"' --include='*.go' internal cmd | grep -v _test.go` shows the three `case` lines in `internal/humanapi/mcp.go` and `internal/chat/broker.go`'s `handoffCheckTool`. **`handoff_check` stays if `internal/chat` still calls it** (the Slack adapter is a sponsored caller): then remove only `task_note` and `task_cancel`.

- [ ] **Step 2: Write the failing test** in `internal/humanapi/mcp_test.go`:

```go
// The unlisted tools an older maku mcp called after its forms are gone: the broker's own answer and
// cancel are the only way in.
func TestTheOldRelaysUnlistedToolsAreGone(t *testing.T) {
	e := setup(t, mcpOn)
	for _, name := range []string{"task_note", "task_cancel"} {
		if _, out := rpc(t, e, viaRoomctl("dev"), "tools/call", map[string]any{"name": name, "arguments": map[string]any{"room": roomID}}); rpcCode(out) != -32602 {
			t.Errorf("%s still answers: %v", name, out)
		}
	}
}
```

- [ ] **Step 3: Run it (FAIL: both still answer), delete the two `case` lines** and the functions only they reached (`go build ./... && task lint` names them), **run `task check`** (exit 0), add one line to `operate/upgrading.md` (`a maku older than <the release of this slice> can no longer use answer or cancel through maku mcp: upgrade it`), **and commit.**

```bash
git add -u internal website
git commit -m "feat(humanapi)!: remove the unlisted tools an older maku mcp called"
```

---

## Self-review

| Spec requirement | Task |
|---|---|
| `maku mcp` forwards every message and adds only the local filesystem tools (D12) | 3, with the keep-or-remove table |
| The relay's copies of `start`, `wait`, `answer`, `cancel` are deleted (D12) | 3 (disconnected), 4 (deleted, proven by `grep` and `unused`) |
| Removed with them: the `tasks/result` polling, the elicitation timeout handling, the `roots/list` wait | 3 (`TestRelayForwardsTasksResultOnce`, `TestRelayAsksTheClientNothing`), 4 |
| `maku setup` configures the direct connection for a proven client, the relay otherwise | 5 |
| A client that speaks 2026-07-28 to the relay | 2 (headers, the modern `404`), 3 (`resultType` on local results) |
| An older broker | 3 (`broker_too_old`), 8 (upgrade order) |
| `maku_rooms_human_mcp_calls_total` kept one minor release, then removed (D13) | 8 (notice), L1 (removal) |
| Guidance reaches a client with no `maku` (D9) | 7 |
| Acceptance on the local k3d factory, recorded in a runbook (D14) | 9 |
| Docs | 6, 8 |
| No approval over MCP (D5) | not changed here; the runbook checks it (row 8) |

Decisions for the owner to see in the pull request, none of which reopens D1–D14: the `coordination_open` verdict and its follow-up; the checkout tools' form replaced by a refusal that names the terminal command; `--advanced` kept as "list the local tools".
