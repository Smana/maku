# Direct MCP, slice 2: 2026-07-28 on `/mcp`, deterministic lists, the conformance gate — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The broker's `POST /mcp` serves MCP 2026-07-28 (stateless, per-request `_meta`) next to the initialize-based 2025-06-18 and 2025-11-25, returns `tools/list` in one fixed order, and the official MCP conformance suite runs against it for both generations as a required CI step.

**Architecture:** `internal/mcpwire` decides each request's generation and checks its envelope in one function, `Classify` (the `_meta` version, the `MCP-Protocol-Version`, `Mcp-Method` and `Mcp-Name` headers, errors -32020 and -32022), and stamps a modern request's results (`resultType`, and `ttlMs` with `cacheScope: "private"` on lists) through a writer wrapper, so no handler changes its own answer. `internal/humanapi` calls `Classify` once in `mcp`, adds `server/discover`, and answers the methods 2026-07-28 removed with `404`. A Go test starts that server and runs the pinned suite against it with a committed expected-failures baseline per revision.

**Tech Stack:** Go 1.27 (stdlib `testing`, `os/exec`), `@modelcontextprotocol/conformance` 0.2.0-alpha.12 through `npx` (Node 24 from `mise.toml`), go-task, GitHub Actions.

**Spec:** [`docs/superpowers/specs/2026-12-03-direct-mcp-connection-design.md`](../specs/2026-12-03-direct-mcp-connection-design.md), section "Protocol generations (D10)" and slice 2 of "Slices". Decisions D1–D14 are fixed.

**Depends on:** slice 1 ([its plan](2026-12-03-direct-mcp-slice1-instrumentation-plan.md)), merged: `mcpwire.Meta`, `mcpwire.ReadMeta`, `mcpwire.Legacy`/`Modern`, and `(*Server).mcp` starting its `mcpobs` call right after the notification branch.

## Global Constraints

- stdlib `testing` only: no testify, gomock or mockery; hand-written fakes; table-driven `t.Run` with behaviour names; one table per generation (spec "Testing and acceptance").
- TDD: the failing test first, then the least code that passes it. `-race` on every `go test`.
- `task check` must exit 0 at the end. Lint through `task lint`, never a bare `golangci-lint run`.
- Every new `.go` file starts with `// SPDX-License-Identifier: Apache-2.0`.
- The wire layer stays hand-written (D10): no MCP SDK is added to `go.mod`.
- `/mcp` stays one `POST` endpoint, one JSON-RPC message per request, no session, no GET stream.
- Versions served: `2025-06-18`, `2025-11-25` (initialize-based) and `2026-07-28` (per request). Error codes, exactly: `HeaderMismatch` -32020, `UnsupportedProtocolVersion` -32022; every protocol refusal of a 2026-07-28 request is HTTP 400, an unknown method HTTP 404 with -32601.
- List results on 2026-07-28 carry `ttlMs` and `cacheScope: "private"`; every result carries `resultType`.
- `tools/list` order: `start`, `wait`, `answer`, `cancel`, `task`, `inbox`, `handoff`, then every other tool in the order the code declares it; on both generations.
- `internal/mcp` (`:8090`) is not changed by this slice.
- A request's own text (a version, a header value, a method) is never logged, and reaches a response only where the specification says to echo it (`data.requested`, clipped to 32 bytes).
- Reader pages under `website/content/docs` pass `task docs`: no design ids, no cluster names, no status tags.
- Never run a command with `HOME=...` or `env -i`.
- Commits in English, conventional style, one concern each, with no `Co-Authored-By` and no "Generated with" line.

---

## Verified before planning

Read in the code:

| Question | Answer |
|---|---|
| How `/mcp` refuses 2026-07-28 today | `internal/humanapi/mcp.go:191-197`: before the body is read, an `MCP-Protocol-Version` header outside `mcpProtocols` (`:32`, `2025-06-18` and `2025-11-25`) is `400` with `-32600`, `id: null` and `data.supported`. `TestMCPProtocolVersionHeader` (`mcp_test.go:128`) pins it; `TestMCPInitialize` (`:114`) pins that `initialize` asking `2026-07-28` is answered `2025-11-25`; `TestMCPMethods` (`:139`) pins `server/discover` as `-32601`. |
| How `:8090` advertises 2026-07-28 | `internal/mcp/server.go:73`: `protocols` lists it, and `initialize` (`:321-332`) answers it as the newest. Only the version string: no `server/discover`, no `_meta`, no `resultType`. This slice leaves it alone. |
| Where the tool list is built | `(*Server).mcpTools` (`internal/humanapi/mcp.go:96`): `handoff`, `inbox`, `task`, `rooms_list`, `room_tail`, `room_fork`, then conditional tools; a sponsored principal gets `run_create` then `sponsoredTools` (`:156`) by name. `tools/call` finds a tool by name (`:286`), so order matters to `tools/list` only. `maku mcp` re-orders the broker's list itself (`internal/maku/localtools.go:72`). |
| Who asserts the current order | `TestHumanToolListStartsWithThree` (`mcp_test.go:189`) and `sponsored_test.go:154` (`handoff,inbox,task,rooms_list,room_tail,room_fork`). |
| How CI gates | `.github/workflows/ci.yaml`: `check-static` and `check-test` joined by the required `check` job (`:122-135`); `release.yaml` re-runs them as `gate-static`, `gate-test`, `gate-harness` joined by `gate` (`:71-85`). Tool versions come from `mise.toml` through `jdx/mise-action`; Node is `24.21.0`. The task file is `taskfile.yaml`. |

Read on the web (2026-12-03):

| Question | Answer | Source |
|---|---|---|
| The modern envelope | Every request carries `_meta` with `io.modelcontextprotocol/protocolVersion` and `…/clientCapabilities` (and SHOULD carry `…/clientInfo`). On HTTP, `MCP-Protocol-Version` MUST equal the `_meta` version, `Mcp-Method` mirrors `method`, and `Mcp-Name` mirrors `params.name` (`tools/call`, `prompts/get`) or `params.uri` (`resources/read`), plain or as `=?base64?…?=`. A mismatch or a missing header is `400` with `-32020`; an unsupported version `400` with `-32022` and `data: {supported, requested}`; an unknown method `404` with `-32601`. | [Streamable HTTP](https://modelcontextprotocol.io/specification/2026-07-28/basic/transports/streamable-http), [Versioning](https://modelcontextprotocol.io/specification/2026-07-28/basic/versioning) |
| `server/discover` | Result: `resultType`, `supportedVersions`, `capabilities`, `_meta["io.modelcontextprotocol/serverInfo"]` (SHOULD), `instructions` (optional), `ttlMs`, `cacheScope`. | [Discovery](https://modelcontextprotocol.io/specification/2026-07-28/server/discover) |
| What 2026-07-28 removed | `initialize`, `notifications/initialized`, `ping`, `logging/setLevel`; core `tasks/*` moved to an extension; `resultType` is `"complete"` or `"input_required"`. | [Changelog](https://modelcontextprotocol.io/specification/2026-07-28/changelog) |
| A dual-era server | "A request carrying modern per-request `_meta` is served statelessly according to this revision. An `initialize` request selects legacy semantics." Both MAY be served on one endpoint. | Versioning, "Backward Compatibility" |
| The suite | `npx @modelcontextprotocol/conformance server --url <url>`; `--requirements <revision>` runs exactly what a revision requires, at that revision's wire; `--expected-failures <file>` is a YAML baseline (`server:` list of `scenario` or `scenario:check-id`), where an unlisted failure and a listed pass both exit 1; `-o, --output-dir`. No option sends a bearer or any header: the server under test must admit the suite unauthenticated. | [README](https://github.com/modelcontextprotocol/conformance), `src/index.ts` on `main` |
| The pin | npm `latest` is `0.1.16` (2026-03-27) and has no 2026-07-28 requirement set. `requirements/2026-07-28.yaml` anchors on `0.2.0-alpha.10`; the `alpha` dist-tag is `0.2.0-alpha.12` (2026-10-01), which `main`'s `package.json` names. The repository's composite Action has no `requirements` input and its example pins `v0.1.11`, so it cannot run this gate: the plan calls `npx` with an exact version. | `npm view @modelcontextprotocol/conformance`, `requirements/*.yaml`, `action.yml` |
| What the suite expects of a server | The scenarios drive the suite's reference fixture: tools such as `test_missing_capability`, `test_logging_tool`, `test_trigger_tool_change`, resources, completion, `subscriptions/listen`. Maku serves none of those, so the scenarios that need them are baselined; the ones that test the protocol itself (`server-stateless`'s discovery, version, header and method checks, `tools-list`, `caching` on the lists) are enforced. | `src/scenarios/server/stateless.ts`, `caching.ts`, `tools.ts` |

## Not confirmed: Task 1 settles it

The suite was read, not run. Three things can only be learnt by running the pinned version: that `0.2.0-alpha.12` as published accepts the flags `main` documents; which scenarios and checks fail against a server that is not the reference fixture; and whether its 2025-11-25 client tolerates a server with no GET stream. Task 1 answers the first with four commands; Task 7 builds the baselines from a real run under stated rules, rather than from a guess.

## Interpretations of the spec

1. **Recognition.** A request is 2026-07-28 when its `_meta` names a protocol version, or when its `MCP-Protocol-Version` header is not one of the initialize-based revisions `/mcp` serves. The second half is what lets the server refuse a modern request with a missing `_meta` in modern terms (`-32602`, `400`), as the suite checks, instead of treating it as a legacy call.
2. **The old `400`/`-32600` is replaced, not kept.** An unserved version in the header alone is now `-32022` with `data.supported` and `data.requested`. A dual-era client reads it as a modern server and retries with a supported version; a legacy-only client was refused before and still is.
3. **Tasks on 2026-07-28 are slice 4.** Under the modern generation `tasks/get` and `tasks/result` are unknown methods (`404`), `tools/list` omits `execution`, a `task` member on `tools/call` is ignored, and `server/discover` declares no tasks extension. The 2025-11-25 task shape is unchanged.
4. **The fixed order applies to a developer's list.** A sponsored principal's list is already fixed by `sponsoredTools` (`run_create` first) and stays as it is. Of the seven tools the spec's table orders, the broker serves `task`, `inbox` and `handoff` today; `start`, `wait`, `answer` and `cancel` take their places in slice 4 with no further change to the order.
5. **`ttlMs` is 60000.** A caller's list changes only with the broker's configuration or the caller's standing; a minute bounds how long a client shows a tool the caller has just lost.
6. **Origin validation is not part of this slice.** `/mcp` trusts the bearer; the suite's `dns-rebinding-protection` scenario targets an unauthenticated localhost server. Task 7 baselines it if it fails, with that reason.

---

## File Structure

| File | Change | Responsibility |
|---|---|---|
| `internal/mcpwire/meta.go` | Modify | `Meta.Capabilities`, `MetaServerInfo` |
| `internal/mcpwire/generation.go` | Create | the two error codes, `Envelope`, `Classify`, `Supported`, the mirrored-header check |
| `internal/mcpwire/generation_test.go` | Create | one table per generation |
| `internal/mcpwire/modern.go` | Create | `Modern`, `IsModern`, `WriteList`, `ListTTLMs`; `resultType` stamped by `Write` |
| `internal/mcpwire/modern_test.go` | Create | stamping and hints |
| `internal/mcpwire/mcpwire.go` | Modify | `Write` stamps a modern result; `ToolOrder`, `Ordered` |
| `internal/mcpwire/mcpwire_test.go` | Modify | `TestOrdered` |
| `internal/humanapi/mcp.go` | Modify | `Classify` in `mcp`, `server/discover`, the 404s, `WriteList`, `Ordered` |
| `internal/humanapi/mcpprompts.go` | Modify | `prompts/list` through `WriteList` |
| `internal/humanapi/mcpmodern_test.go` | Create | the 2026-07-28 table |
| `internal/humanapi/mcp_test.go`, `sponsored_test.go` | Modify | the replaced refusal; the fixed order |
| `internal/humanapi/mcpconformance_test.go` | Create | the suite against a server the test starts |
| `internal/humanapi/testdata/mcp-conformance/2025-11-25.yaml`, `2026-07-28.yaml` | Create | the expected-failures baselines |
| `internal/humanapi/testdata/README.md` | Modify | what the baselines are and how they change |
| `taskfile.yaml` | Modify | `mcp:conformance` |
| `.github/workflows/ci.yaml`, `release.yaml` | Modify | the job, joined into the required check and the release gate |
| `website/content/docs/reference/api.md`, `AGENTS.md`, `CONTRIBUTING.md` | Modify | the wire, the gate |

---

## Task 1: verify the pinned suite

No code. It settles what the plan could not confirm from the README, and fails fast if the pin is wrong.

**Files:** none.

- [ ] **Step 1: Run the four commands.** From the repository root, with `mise`'s Node on PATH:

```bash
node --version
npm view @modelcontextprotocol/conformance dist-tags --json
npx --yes @modelcontextprotocol/conformance@0.2.0-alpha.12 server --help
npx --yes @modelcontextprotocol/conformance@0.2.0-alpha.12 list --requirements 2026-07-28
npx --yes @modelcontextprotocol/conformance@0.2.0-alpha.12 list --requirements 2025-11-25
```

Expected:

| Command | Must show |
|---|---|
| `node --version` | `v24.` (the `mise.toml` pin) |
| `dist-tags` | an `alpha` tag at `0.2.0-alpha.12` or later |
| `server --help` | `--url <url>`, `--requirements <revision>`, `--expected-failures <path>`, `-o, --output-dir <path>`, `--timeout <ms>` |
| `list --requirements 2026-07-28` | a server list containing `server-stateless`, `tools-list`, `prompts-list`, `caching` |
| `list --requirements 2025-11-25` | a server list containing `server-initialize`, `ping`, `tools-list`, `prompts-list` |

- [ ] **Step 2: Decide the pin.** One rule, in this order:

1. Every row holds: the pin is `0.2.0-alpha.12`. Go on.
2. `latest` in `dist-tags` is `0.2.0` or later and `npx --yes @modelcontextprotocol/conformance@<latest> list --requirements 2026-07-28` prints the same list: use that exact version instead, everywhere this plan writes `0.2.0-alpha.12` (one constant, `conformanceSuite`, in Task 6).
3. A flag is missing from `server --help`: stop and report which one, with the command's output. Do not substitute `--suite` or `--spec-version`: they run the suite as it is today, not what a revision requires.

- [ ] **Step 3: Record it.** Nothing to commit. Keep the two `list` outputs: Task 7's baselines are checked against them.

---

## Task 2: `mcpwire.Classify`, the per-request generation

**Files:**
- Modify: `internal/mcpwire/meta.go` (slice 1's file: the `Meta` struct and `ReadMeta`, and the `Meta*` constants)
- Create: `internal/mcpwire/generation.go`
- Test: `internal/mcpwire/generation_test.go`

**Interfaces:**
- Consumes: `Request`, `Error`, `InvalidParams` (`mcpwire.go:49-71`); `Meta`, `ReadMeta`, `Generation`, `Legacy`, `Modern`, `MetaProtocolVersion`, `MetaClientCapabilities` (slice 1).
- Produces:
  - `const HeaderMismatch = -32020`, `UnsupportedProtocolVersion = -32022`.
  - `const MetaServerInfo = "io.modelcontextprotocol/serverInfo"`; `Meta.Capabilities bool` (whether `_meta` carries `clientCapabilities` as an object).
  - `type Envelope struct { Generation Generation; Version string; Meta Meta }`.
  - `func Supported(legacy, modern []string) []string`: every version served, newest first.
  - `func Classify(h http.Header, req Request, legacy, modern []string) (Envelope, int, *Error)`: the request's envelope, or the HTTP status and JSON-RPC error to refuse it with. `legacy` is oldest first, as `humanapi.mcpProtocols` is.

- [ ] **Step 1: Write the failing tests.** Create `internal/mcpwire/generation_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package mcpwire

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

var (
	legacyVersions = []string{"2025-06-18", "2025-11-25"}
	modernVersions = []string{"2026-07-28"}
)

const goodMeta = `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientInfo":{"name":"c","version":"1"},"io.modelcontextprotocol/clientCapabilities":{}}`

func classify(method, params string, kv ...string) (Envelope, int, *Error) {
	h := http.Header{}
	for i := 0; i+1 < len(kv); i += 2 {
		h.Set(kv[i], kv[i+1])
	}
	return Classify(h, Request{JSONRPC: "2.0", ID: json.RawMessage(`7`), Method: method, Params: json.RawMessage(params)},
		legacyVersions, modernVersions)
}

// The initialize-based generation: no version in _meta, and no header or a served one.
func TestClassifyLegacy(t *testing.T) {
	for name, c := range map[string]struct {
		method, params string
		headers        []string
		version        string
	}{
		"initialize carries no header":            {"initialize", `{"protocolVersion":"2025-11-25"}`, nil, ""},
		"a later call names the negotiated one":   {"tools/list", ``, []string{"MCP-Protocol-Version", "2025-11-25"}, "2025-11-25"},
		"the older served revision":               {"tools/call", `{"name":"task"}`, []string{"MCP-Protocol-Version", "2025-06-18"}, "2025-06-18"},
		"mirrored headers are not asked of it":    {"tools/call", `{"name":"task"}`, []string{"Mcp-Name", "other"}, ""},
		"trace context alone does not make it modern": {"tools/list", `{"_meta":{"traceparent":"00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"}}`, nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			env, status, err := classify(c.method, c.params, c.headers...)
			if err != nil || status != http.StatusOK || env.Generation != Legacy || env.Version != c.version {
				t.Fatalf("env %+v status %d err %+v", env, status, err)
			}
		})
	}
}

// The per-request generation: _meta names the version, and three headers mirror the body.
func TestClassifyModern(t *testing.T) {
	std := func(method string, more ...string) []string {
		return append([]string{"MCP-Protocol-Version", "2026-07-28", "Mcp-Method", method}, more...)
	}
	t.Run("accepted", func(t *testing.T) {
		for name, c := range map[string]struct {
			method, params string
			headers        []string
		}{
			"discover":                        {"server/discover", `{` + goodMeta + `}`, std("server/discover")},
			"a tool call with its name":       {"tools/call", `{"name":"task",` + goodMeta + `}`, std("tools/call", "Mcp-Name", "task")},
			"a name padded with spaces":       {"tools/call", `{"name":"task",` + goodMeta + `}`, std("tools/call", "Mcp-Name", "  task  ")},
			"a name in the base64 form":       {"prompts/get", `{"name":"tâche",` + goodMeta + `}`, std("prompts/get", "Mcp-Name", "=?base64?dMOiY2hl?=")},
			"a resource by its uri":           {"resources/read", `{"uri":"skill://maku-handoff/SKILL.md",` + goodMeta + `}`, std("resources/read", "Mcp-Name", "skill://maku-handoff/SKILL.md")},
			"no clientInfo: it is a SHOULD":   {"tools/list", `{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}}`, std("tools/list")},
			"a list needs no Mcp-Name":        {"tools/list", `{` + goodMeta + `}`, std("tools/list")},
		} {
			t.Run(name, func(t *testing.T) {
				env, status, err := classify(c.method, c.params, c.headers...)
				if err != nil || status != http.StatusOK || env.Generation != Modern || env.Version != "2026-07-28" {
					t.Fatalf("env %+v status %d err %+v", env, status, err)
				}
			})
		}
	})
	t.Run("refused with 400", func(t *testing.T) {
		v999 := strings.ReplaceAll(goodMeta, "2026-07-28", "v999.0.0")
		for name, c := range map[string]struct {
			method, params string
			headers        []string
			code           int
			data           string // fmt.Sprint of error.data; "" for none
		}{
			"a version nobody serves": {"server/discover", `{` + v999 + `}`, []string{"MCP-Protocol-Version", "v999.0.0", "Mcp-Method", "server/discover"},
				UnsupportedProtocolVersion, "map[requested:v999.0.0 supported:[2026-07-28 2025-11-25 2025-06-18]]"},
			"a legacy version named per request": {"tools/list", `{` + strings.ReplaceAll(goodMeta, "2026-07-28", "2025-11-25") + `}`,
				[]string{"MCP-Protocol-Version", "2025-11-25", "Mcp-Method", "tools/list"},
				UnsupportedProtocolVersion, "map[requested:2025-11-25 supported:[2026-07-28 2025-11-25 2025-06-18]]"},
			"an unserved header and no _meta": {"tools/list", ``, []string{"MCP-Protocol-Version", "2025-03-26"},
				UnsupportedProtocolVersion, "map[requested:2025-03-26 supported:[2026-07-28 2025-11-25 2025-06-18]]"},
			"the header and _meta disagree: the mismatch is told first": {"server/discover", `{` + v999 + `}`, std("server/discover"), HeaderMismatch, ""},
			"no version header":                 {"tools/list", `{` + goodMeta + `}`, []string{"Mcp-Method", "tools/list"}, HeaderMismatch, ""},
			"no Mcp-Method":                     {"tools/list", `{` + goodMeta + `}`, []string{"MCP-Protocol-Version", "2026-07-28"}, HeaderMismatch, ""},
			"Mcp-Method names another method":   {"tools/call", `{"name":"task",` + goodMeta + `}`, std("tools/list", "Mcp-Name", "task"), HeaderMismatch, ""},
			"Mcp-Method differs by case":        {"tools/list", `{` + goodMeta + `}`, []string{"MCP-Protocol-Version", "2026-07-28", "Mcp-Method", "Tools/List"}, HeaderMismatch, ""},
			"no Mcp-Name on a tool call":        {"tools/call", `{"name":"task",` + goodMeta + `}`, std("tools/call"), HeaderMismatch, ""},
			"Mcp-Name names another tool":       {"tools/call", `{"name":"task",` + goodMeta + `}`, std("tools/call", "Mcp-Name", "inbox"), HeaderMismatch, ""},
			"Mcp-Name is broken base64":         {"tools/call", `{"name":"task",` + goodMeta + `}`, std("tools/call", "Mcp-Name", "=?base64?%%%?="), HeaderMismatch, ""},
			"a modern header and no _meta":      {"tools/list", `{}`, std("tools/list"), InvalidParams, ""},
			"no clientCapabilities":             {"tools/list", `{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}}`, std("tools/list"), InvalidParams, ""},
			"clientCapabilities that is no object": {"tools/list", `{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":"all"}}`, std("tools/list"), InvalidParams, ""},
		} {
			t.Run(name, func(t *testing.T) {
				env, status, err := classify(c.method, c.params, c.headers...)
				if err == nil || status != http.StatusBadRequest || err.Code != c.code || env.Generation != Modern {
					t.Fatalf("env %+v status %d err %+v, want 400 and %d", env, status, err, c.code)
				}
				got := ""
				if err.Data != nil {
					got = fmt.Sprint(err.Data)
				}
				if got != c.data {
					t.Fatalf("data %q, want %q", got, c.data)
				}
			})
		}
	})
	t.Run("the echoed version is clipped", func(t *testing.T) {
		long := strings.Repeat("9", 200)
		_, _, err := classify("tools/list", ``, "MCP-Protocol-Version", long)
		if err == nil || err.Code != UnsupportedProtocolVersion || len(err.Data.(map[string]any)["requested"].(string)) != 32 {
			t.Fatalf("err %+v", err)
		}
	})
}

func TestSupported(t *testing.T) {
	if got := strings.Join(Supported(legacyVersions, modernVersions), ","); got != "2026-07-28,2025-11-25,2025-06-18" {
		t.Fatalf("Supported = %s", got)
	}
}
```

- [ ] **Step 2: Run them and see them fail.**

```bash
go test ./internal/mcpwire -run 'TestClassify|TestSupported' -race -count=1
```

Expected: build failure, `undefined: Classify`, `undefined: Envelope`, `undefined: HeaderMismatch`.

- [ ] **Step 3: Implement.**

In `internal/mcpwire/meta.go`, add to the `Meta*` constants:

```go
	MetaServerInfo         = "io.modelcontextprotocol/serverInfo"
```

add to `Meta`, after `ClientName`:

```go
	// Capabilities reports that _meta carries clientCapabilities as an object, which every
	// per-request request must.
	Capabilities bool
```

and in `ReadMeta`, before `m.ProtocolVersion = str(MetaProtocolVersion)`:

```go
	var caps map[string]json.RawMessage
	m.Capabilities = json.Unmarshal(p.Meta[MetaClientCapabilities], &caps) == nil && caps != nil
```

Slice 1's `TestReadMeta` compares whole `Meta` values: in its row "a per-request version is the modern generation", whose `_meta` has `clientCapabilities: {}`, add `Capabilities: true` to the expected `Meta`.

Create `internal/mcpwire/generation.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package mcpwire

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"
)

// The error codes MCP 2026-07-28 reserves for a request's envelope.
const (
	HeaderMismatch             = -32020
	UnsupportedProtocolVersion = -32022
)

// The headers a per-request request mirrors its body into.
const (
	headerVersion = "MCP-Protocol-Version"
	headerMethod  = "Mcp-Method"
	headerName    = "Mcp-Name"
)

// maxEchoedVersion bounds the requested version an error echoes back.
const maxEchoedVersion = 32

// Envelope is one request's protocol envelope, as Classify read it.
type Envelope struct {
	Generation Generation
	// Version is the revision the request runs under: _meta's on a Modern request, the header's
	// (or "" before initialize answered) on a Legacy one.
	Version string
	Meta    Meta
}

// Supported is every version a server serves, newest first: modern, then legacy from its newest.
// legacy is given oldest first.
func Supported(legacy, modern []string) []string {
	out := slices.Clone(modern)
	for i := len(legacy) - 1; i >= 0; i-- {
		out = append(out, legacy[i])
	}
	return out
}

// Classify decides req's generation, per request, and checks its envelope. A request is Modern
// when its _meta names a protocol version, or when its MCP-Protocol-Version header is not one of
// the legacy revisions; otherwise it is Legacy and nothing more is asked of it. A Modern request
// must name a served version, mirror it in MCP-Protocol-Version, carry clientCapabilities, and
// mirror its method in Mcp-Method and, on tools/call, prompts/get and resources/read, its name or
// uri in Mcp-Name. A refusal comes with its HTTP status (400) and its error: HeaderMismatch,
// UnsupportedProtocolVersion with the supported list and the requested version, or InvalidParams
// for a missing _meta member. legacy is oldest first.
func Classify(h http.Header, req Request, legacy, modern []string) (Envelope, int, *Error) {
	meta := ReadMeta(req)
	hdr := strings.TrimSpace(h.Get(headerVersion))
	if meta.ProtocolVersion == "" && (hdr == "" || slices.Contains(legacy, hdr)) {
		return Envelope{Generation: Legacy, Version: hdr, Meta: meta}, http.StatusOK, nil
	}
	env := Envelope{Generation: Modern, Version: meta.ProtocolVersion, Meta: meta}
	refuse := func(code int, msg string, data any) (Envelope, int, *Error) {
		return env, http.StatusBadRequest, &Error{Code: code, Message: msg, Data: data}
	}
	unsupported := func(v string) (Envelope, int, *Error) {
		if len(v) > maxEchoedVersion {
			v = v[:maxEchoedVersion]
		}
		return refuse(UnsupportedProtocolVersion, "Unsupported protocol version",
			map[string]any{"supported": Supported(legacy, modern), "requested": v})
	}
	switch {
	case meta.ProtocolVersion == "" && !slices.Contains(modern, hdr):
		return unsupported(hdr)
	case meta.ProtocolVersion == "":
		return refuse(InvalidParams, "params._meta lacks "+MetaProtocolVersion, nil)
	case hdr != meta.ProtocolVersion:
		return refuse(HeaderMismatch, "Header mismatch: "+headerVersion+" does not match "+MetaProtocolVersion, nil)
	case !slices.Contains(modern, meta.ProtocolVersion):
		return unsupported(meta.ProtocolVersion)
	case !meta.Capabilities:
		return refuse(InvalidParams, "params._meta lacks "+MetaClientCapabilities, nil)
	case strings.TrimSpace(h.Get(headerMethod)) != req.Method:
		return refuse(HeaderMismatch, "Header mismatch: "+headerMethod+" does not match the request's method", nil)
	}
	if want, mirrored := mirroredName(req); mirrored {
		if got, ok := headerValue(h.Get(headerName)); !ok || got != want {
			return refuse(HeaderMismatch, "Header mismatch: "+headerName+" does not match the request's name", nil)
		}
	}
	return env, http.StatusOK, nil
}

// mirroredName is the body value Mcp-Name mirrors, for the three methods that have one.
func mirroredName(req Request) (string, bool) {
	var p struct {
		Name string `json:"name"`
		URI  string `json:"uri"`
	}
	switch req.Method {
	case "tools/call", "prompts/get":
		_ = json.Unmarshal(req.Params, &p)
		return p.Name, true
	case "resources/read":
		_ = json.Unmarshal(req.Params, &p)
		return p.URI, true
	}
	return "", false
}

// headerValue is a mirrored header's value as the body spells it: surrounding whitespace dropped,
// and the =?base64?…?= form decoded. false: the encoded form does not decode to UTF-8.
func headerValue(v string) (string, bool) {
	v = strings.TrimSpace(v)
	enc, ok := strings.CutPrefix(v, "=?base64?")
	if !ok {
		return v, true
	}
	if enc, ok = strings.CutSuffix(enc, "?="); !ok {
		return v, true
	}
	b, err := base64.StdEncoding.DecodeString(enc)
	if err != nil || !utf8.Valid(b) {
		return "", false
	}
	return string(b), true
}
```

- [ ] **Step 4: Run and see them pass.**

```bash
go test ./internal/mcpwire -race -count=1
```

Expected: `ok  	github.com/Smana/maku/internal/mcpwire`.

- [ ] **Step 5: Commit.**

```bash
git add internal/mcpwire/meta.go internal/mcpwire/meta_test.go internal/mcpwire/generation.go internal/mcpwire/generation_test.go
git commit -m "feat(mcpwire): decide a request's generation and check its envelope"
```

---

## Task 3: a modern request's results, and the fixed tool order

**Files:**
- Create: `internal/mcpwire/modern.go`, `internal/mcpwire/modern_test.go`
- Modify: `internal/mcpwire/mcpwire.go:9-16` (imports), `:18-47` (after the tool names), `:107-111` (`Write`)
- Modify: `internal/mcpwire/mcpwire_test.go` (append `TestOrdered`)

**Interfaces:**
- Consumes: `Write`, `Response`, the tool name constants (`mcpwire.go:21-47`).
- Produces:
  - `func Modern(w http.ResponseWriter) http.ResponseWriter`; `func IsModern(w http.ResponseWriter) bool`.
  - `Write` adds `"resultType": "complete"` to an object result written through a `Modern` writer, unless the result already names one. Errors and legacy writers are untouched.
  - `const ListTTLMs = 60000`; `func WriteList(w http.ResponseWriter, id json.RawMessage, result map[string]any)`: `Write`, with `ttlMs` and `cacheScope: "private"` added on a `Modern` writer.
  - `var ToolOrder = []string{Start, Wait, Answer, Cancel, Task, Inbox, Handoff}`; `func Ordered[T any](items []T, name func(T) string) []T`.

- [ ] **Step 1: Write the failing tests.** Create `internal/mcpwire/modern_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package mcpwire

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func written(t *testing.T, write func(w http.ResponseWriter)) map[string]any {
	t.Helper()
	rec := httptest.NewRecorder()
	write(rec)
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s: %v", rec.Body, err)
	}
	return out
}

func TestWriteStampsAModernResult(t *testing.T) {
	id := json.RawMessage(`1`)
	tool, _ := ToolResult(map[string]string{"state": "<running>"})
	for name, c := range map[string]struct {
		result any
		want   string // resultType through a Modern writer
	}{
		"a map":                         {map[string]any{"tools": []string{}}, "complete"},
		"a tool result":                 {tool, "complete"},
		"a built content":               {ImageResult("shot", "image/png", []byte{1}), "complete"},
		"a struct":                      {struct{ Task string `json:"task"` }{"x"}, "complete"},
		"a result that names its own":   {map[string]any{"resultType": "input_required", "inputRequests": map[string]any{}}, "input_required"},
	} {
		t.Run(name, func(t *testing.T) {
			legacy := written(t, func(w http.ResponseWriter) { Write(w, id, c.result, nil) })
			if _, has := legacy["result"].(map[string]any)["resultType"]; has && c.want == "complete" {
				t.Fatalf("a legacy result carries resultType: %v", legacy)
			}
			modern := written(t, func(w http.ResponseWriter) { Write(Modern(w), id, c.result, nil) })
			if got := modern["result"].(map[string]any)["resultType"]; got != c.want {
				t.Fatalf("resultType %v, want %s: %v", got, c.want, modern)
			}
		})
	}
	t.Run("the rest of the result is unchanged", func(t *testing.T) {
		modern := written(t, func(w http.ResponseWriter) { Write(Modern(w), id, tool, nil) })
		res := modern["result"].(map[string]any)
		if res["structuredContent"].(map[string]any)["state"] != "<running>" || res["content"].([]any)[0].(map[string]any)["text"] != `{"state":"<running>"}` {
			t.Fatalf("result %v", res)
		}
	})
	t.Run("an error is not stamped", func(t *testing.T) {
		out := written(t, func(w http.ResponseWriter) { Write(Modern(w), id, nil, &Error{Code: MethodNotFound, Message: "no"}) })
		if _, has := out["result"]; has || out["error"].(map[string]any)["code"] != float64(MethodNotFound) {
			t.Fatalf("%v", out)
		}
	})
	t.Run("a result that is no object is left alone", func(t *testing.T) {
		out := written(t, func(w http.ResponseWriter) { Write(Modern(w), id, []int{1}, nil) })
		if _, ok := out["result"].([]any); !ok {
			t.Fatalf("%v", out)
		}
	})
}

func TestWriteList(t *testing.T) {
	id := json.RawMessage(`1`)
	list := map[string]any{"tools": []string{"task"}}
	legacy := written(t, func(w http.ResponseWriter) { WriteList(w, id, list) })["result"].(map[string]any)
	if len(legacy) != 1 {
		t.Fatalf("a legacy list gained fields: %v", legacy)
	}
	modern := written(t, func(w http.ResponseWriter) { WriteList(Modern(w), id, list) })["result"].(map[string]any)
	if modern["ttlMs"] != float64(ListTTLMs) || modern["cacheScope"] != "private" || modern["resultType"] != "complete" || modern["tools"] == nil {
		t.Fatalf("a modern list: %v", modern)
	}
	if len(list) != 1 {
		t.Fatalf("WriteList changed its argument: %v", list)
	}
}

func TestIsModern(t *testing.T) {
	rec := httptest.NewRecorder()
	w := Modern(rec)
	if IsModern(rec) || !IsModern(w) {
		t.Fatal("IsModern")
	}
	// A response controller reaches the writer underneath.
	if err := http.NewResponseController(w).Flush(); err != nil {
		t.Fatalf("the wrapper hides the writer: %v", err)
	}
	w.WriteHeader(http.StatusNotFound)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status %d", rec.Code)
	}
}
```

Append to `internal/mcpwire/mcpwire_test.go`:

```go
// tools/list has one fixed order: the default surface first, in the order the design gives it,
// then every other tool as the server declares it.
func TestOrdered(t *testing.T) {
	name := func(s string) string { return s }
	for in, want := range map[string]string{
		"handoff,inbox,task,rooms_list,room_tail,room_fork": "task,inbox,handoff,rooms_list,room_tail,room_fork",
		"room_fork,handoff,cancel,answer,wait,start,inbox,task,rooms_list": "start,wait,answer,cancel,task,inbox,handoff,room_fork,rooms_list",
		"rooms_list,room_tail": "rooms_list,room_tail",
		"":                     "",
	} {
		var items []string
		if in != "" {
			items = strings.Split(in, ",")
		}
		before := strings.Join(items, ",")
		if got := strings.Join(Ordered(items, name), ","); got != want {
			t.Errorf("Ordered(%s) = %s, want %s", in, got, want)
		}
		if strings.Join(items, ",") != before {
			t.Errorf("Ordered changed its argument: %v", items)
		}
	}
	if strings.Join(ToolOrder, ",") != "start,wait,answer,cancel,task,inbox,handoff" {
		t.Fatalf("ToolOrder = %v", ToolOrder)
	}
}
```

- [ ] **Step 2: Run them and see them fail.**

```bash
go test ./internal/mcpwire -run 'TestWriteStampsAModernResult|TestWriteList|TestIsModern|TestOrdered' -race -count=1
```

Expected: build failure, `undefined: Modern`, `undefined: WriteList`, `undefined: Ordered`.

- [ ] **Step 3: Implement.**

Create `internal/mcpwire/modern.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package mcpwire

import (
	"encoding/json"
	"maps"
	"net/http"
)

// ListTTLMs is how long a client may keep a list result, in milliseconds: a caller's list changes
// only with the broker's configuration or the caller's standing.
const ListTTLMs = 60000

// modernWriter marks a response as a per-request (2026-07-28) request's: Write stamps its results.
type modernWriter struct{ http.ResponseWriter }

// Unwrap lets an http.ResponseController reach the writer underneath.
func (m modernWriter) Unwrap() http.ResponseWriter { return m.ResponseWriter }

// Modern wraps w for a request Classify found Modern: every result Write sends through it carries
// resultType, and a list WriteList sends carries its caching hints. The handler that answers
// writes as it always did.
func Modern(w http.ResponseWriter) http.ResponseWriter { return modernWriter{w} }

// IsModern reports whether w was wrapped by Modern.
func IsModern(w http.ResponseWriter) bool {
	_, ok := w.(modernWriter)
	return ok
}

// complete is result with resultType "complete", for a JSON object that names none; anything
// else (an array, a value that does not marshal) is returned as it is.
func complete(result any) any {
	b, err := json.Marshal(result)
	if err != nil {
		return result
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(b, &obj) != nil || obj == nil {
		return result
	}
	if _, named := obj["resultType"]; !named {
		obj["resultType"] = json.RawMessage(`"complete"`)
	}
	return obj
}

// WriteList is Write for a cacheable result (server/discover and the list methods): through a
// Modern writer it carries ttlMs and cacheScope "private", since a list depends on the caller.
func WriteList(w http.ResponseWriter, id json.RawMessage, result map[string]any) {
	if IsModern(w) {
		result = maps.Clone(result)
		result["ttlMs"] = ListTTLMs
		result["cacheScope"] = "private"
	}
	Write(w, id, result, nil)
}
```

In `internal/mcpwire/mcpwire.go`, replace `Write` (`:107-111`):

```go
// Write sends Response(id, result, e) as the JSON body. The caller writes any status first. A
// result written through a Modern writer carries resultType.
func Write(w http.ResponseWriter, id json.RawMessage, result any, e *Error) {
	if e == nil && IsModern(w) {
		result = complete(result)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(Response(id, result, e))
}
```

After the tool name constants (`:47`), add (and add `"cmp"` and `"slices"` to the imports):

```go
// ToolOrder is the order tools/list gives the default tool surface in, on every protocol
// generation: a fixed order lets a client cache the list and keeps a model's prompt cache warm.
var ToolOrder = []string{Start, Wait, Answer, Cancel, Task, Inbox, Handoff}

// Ordered is items with the ToolOrder tools first, in that order, then every other item in the
// order given. items is not changed.
func Ordered[T any](items []T, name func(T) string) []T {
	rank := func(v T) int {
		if i := slices.Index(ToolOrder, name(v)); i >= 0 {
			return i
		}
		return len(ToolOrder)
	}
	out := slices.Clone(items)
	slices.SortStableFunc(out, func(a, b T) int { return cmp.Compare(rank(a), rank(b)) })
	return out
}
```

Update the package comment's last sentence (`mcpwire.go:5-6`) to: "It knows no method's handler and no caller; each server keeps its own. Its vocabulary is the tool names both sides must agree on and a request's envelope: its generation, its `_meta` and the headers that mirror it."

- [ ] **Step 4: Run and see them pass.**

```bash
go test ./internal/mcpwire -race -count=1
```

Expected: `ok  	github.com/Smana/maku/internal/mcpwire`.

- [ ] **Step 5: Commit.**

```bash
git add internal/mcpwire
git commit -m "feat(mcpwire): stamp a modern request's results and fix the tool order"
```

---

## Task 4: `tools/list` in the fixed order

Its own task: it changes what a legacy client sees today, so it is reviewed apart from the new generation.

**Files:**
- Modify: `internal/humanapi/mcp.go:125-127` (`mcpTools`, the non-sponsored return)
- Modify: `internal/humanapi/mcp_test.go:189-227` (`TestHumanToolListStartsWithThree`)
- Modify: `internal/humanapi/sponsored_test.go:154-156`

**Interfaces:**
- Consumes: `mcpwire.Ordered`, `mcpwire.ToolOrder` (Task 3); `tools`, `toolNames` (`sponsored_test.go:78`).
- Produces: a developer's `tools/list` is `task`, `inbox`, `handoff`, then `rooms_list`, `room_tail`, `room_fork` and any conditional tool in declaration order. A sponsored principal's list is unchanged.

- [ ] **Step 1: Change the tests first.** In `internal/humanapi/mcp_test.go`, rename `TestHumanToolListStartsWithThree` to `TestHumanToolListOrderIsFixed` and replace its innermost body (`:205-222`) with:

```go
					e := setup(t, opts...)
					list := tools(t, e, viaRoomctl("dev"))
					if len(list) < 6 {
						t.Fatalf("too few tools: %v", list)
					}
					names := make([]string, 0, len(list))
					for _, tool := range list {
						names = append(names, fmt.Sprint(tool["name"]))
					}
					got := strings.Join(names, ",")
					// The default surface first, in the design's order; then the rest as declared.
					if !strings.HasPrefix(got, "task,inbox,handoff,rooms_list,room_tail,room_fork") {
						t.Fatalf("tools/list = %s, want task,inbox,handoff,rooms_list,room_tail,room_fork first", got)
					}
					if again := toolNames(t, e, viaRoomctl("dev")); again != got {
						t.Fatalf("two lists differ: %s then %s", got, again)
					}
					const wantInboxDesc = "Use to see what is waiting for the developer across their tasks."
					if list[1]["description"] != wantInboxDesc {
						t.Fatalf("inbox description = %q, want %q", list[1]["description"], wantInboxDesc)
					}
```

In `internal/humanapi/sponsored_test.go:154-156`, change both literals from `handoff,inbox,task,rooms_list,room_tail,room_fork` to `task,inbox,handoff,rooms_list,room_tail,room_fork`. Leave the two sponsored assertions above it (`run_create,handoff,task,inbox,room_tail…`) as they are: they pin that a sponsored list does not move.

- [ ] **Step 2: Run them and see them fail.**

```bash
go test ./internal/humanapi -run 'TestHumanToolListOrderIsFixed|Sponsored' -race -count=1
```

Expected: FAIL, `tools/list = handoff,inbox,task,rooms_list,room_tail,room_fork, want task,inbox,handoff,rooms_list,room_tail,room_fork first`, and the same pair in the sponsored test's "human broker list" message.

- [ ] **Step 3: Implement.** In `internal/humanapi/mcp.go`, in `mcpTools`, replace the non-sponsored return (`:125-127`):

```go
	if !p.Sponsored {
		// One fixed order, on every protocol generation (mcpwire.ToolOrder): a client caches the list.
		return mcpwire.Ordered(all, func(t mcpTool) string { return t.name })
	}
```

Update `mcpTools`' doc comment (`:95`) to "mcpTools is the tool list, in tools/list order: a developer's in mcpwire.ToolOrder, then as declared; a sponsored principal's as sponsoredTools gives it."

- [ ] **Step 4: Run and see them pass, with every test that lists tools.**

```bash
go test ./internal/humanapi -run 'Tool|Sponsored|MCP|Relay|Schema|Prompts' -race -count=1
go test ./internal/maku -run 'ToolList|MCP' -race -count=1
```

Expected: both `ok`. `internal/maku`'s relay orders its own list (`localtools.go:72`), so its tests do not move.

- [ ] **Step 5: Commit.**

```bash
git add internal/humanapi/mcp.go internal/humanapi/mcp_test.go internal/humanapi/sponsored_test.go
git commit -m "feat(humanapi): return tools/list in one fixed order"
```

---

## Task 5: `/mcp` serves 2026-07-28

**Files:**
- Modify: `internal/humanapi/mcp.go:30-35` (the version lists), `:175-249` (`mcp`), `:251-272` (after `mcpInitialize`), `:275-323` (`mcpCall`)
- Modify: `internal/humanapi/mcpprompts.go:108` (`mcpPromptsList`'s write)
- Modify: `internal/humanapi/mcp_test.go:126-137` (`TestMCPProtocolVersionHeader`)
- Test: `internal/humanapi/mcpmodern_test.go` (create)

**Interfaces:**
- Consumes: `mcpwire.Classify`, `Envelope`, `Supported`, `HeaderMismatch`, `UnsupportedProtocolVersion`, `MetaServerInfo`, `MetaProtocolVersion`, `MetaClientInfo`, `MetaClientCapabilities` (Task 2); `mcpwire.Modern`, `IsModern`, `WriteList`, `ListTTLMs` (Task 3); `setup`, `mcpOn`, `viaRoomctl`, `rpc`, `rpcCode`, `scrape` (`mcp_test.go`, `ws_test.go`); slice 1's `s.MCPObserver.Start` in `mcp`.
- Produces: `var mcpModern = []string{"2026-07-28"}`; `(*Server).mcpDiscover`; `mcpNoMethod`. Wire behaviour: the table in the test below.

- [ ] **Step 1: Write the failing tests.** Create `internal/humanapi/mcpmodern_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"fmt"
	"maps"
	"net/http"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/mcpwire"
)

// modernMeta is the _meta a 2026-07-28 request carries.
func modernMeta(version string) map[string]any {
	return map[string]any{mcpwire.MetaProtocolVersion: version,
		mcpwire.MetaClientInfo:         map[string]any{"name": "claude-code", "version": "2.1"},
		mcpwire.MetaClientCapabilities: map[string]any{}}
}

// modern sends one 2026-07-28 request as dev: its _meta and the three headers that mirror it.
func modern(t *testing.T, e env, method string, params map[string]any, kv ...string) (int, map[string]any) {
	t.Helper()
	p := maps.Clone(params)
	if p == nil {
		p = map[string]any{}
	}
	p["_meta"] = modernMeta("2026-07-28")
	h := viaRoomctl("dev", "MCP-Protocol-Version", "2026-07-28", "Mcp-Method", method)
	if name, ok := p["name"].(string); ok {
		h.Set("Mcp-Name", name)
	}
	for i := 0; i+1 < len(kv); i += 2 {
		if kv[i+1] == "" {
			h.Del(kv[i])
		} else {
			h.Set(kv[i], kv[i+1])
		}
	}
	return rpc(t, e, h, method, p)
}

func result(t *testing.T, out map[string]any) map[string]any {
	t.Helper()
	res, ok := out["result"].(map[string]any)
	if !ok {
		t.Fatalf("no result: %v", out)
	}
	return res
}

func TestMCPModernDiscover(t *testing.T) {
	e := setup(t, mcpOn)
	code, out := modern(t, e, "server/discover", nil)
	res := result(t, out)
	if code != http.StatusOK || res["resultType"] != "complete" || res["cacheScope"] != "private" || res["ttlMs"] != float64(mcpwire.ListTTLMs) {
		t.Fatalf("%d %v", code, res)
	}
	if got := fmt.Sprint(res["supportedVersions"]); got != "[2026-07-28 2025-11-25 2025-06-18]" {
		t.Errorf("supportedVersions %s", got)
	}
	caps := res["capabilities"].(map[string]any)
	if caps["tools"] == nil || caps["prompts"] == nil || caps["tasks"] != nil || caps["extensions"] != nil {
		t.Errorf("capabilities %v: tools and prompts, and no tasks before the broker serves them per request", caps)
	}
	info := res["_meta"].(map[string]any)[mcpwire.MetaServerInfo].(map[string]any)
	if info["name"] != "maku-broker" || info["version"] == "" || !strings.Contains(fmt.Sprint(res["instructions"]), "untrusted: true") {
		t.Errorf("identity %v, instructions %v", info, res["instructions"])
	}
}

func TestMCPModernResults(t *testing.T) {
	e := setup(t, mcpOn)
	t.Run("lists carry resultType and their caching hints", func(t *testing.T) {
		for _, method := range []string{"tools/list", "prompts/list"} {
			_, out := modern(t, e, method, nil)
			res := result(t, out)
			if res["resultType"] != "complete" || res["ttlMs"] != float64(mcpwire.ListTTLMs) || res["cacheScope"] != "private" {
				t.Errorf("%s: %v", method, res)
			}
		}
	})
	t.Run("a tool list is the legacy one, without execution", func(t *testing.T) {
		_, out := modern(t, e, "tools/list", nil)
		names := []string{}
		for _, tool := range result(t, out)["tools"].([]any) {
			entry := tool.(map[string]any)
			names = append(names, fmt.Sprint(entry["name"]))
			if _, has := entry["execution"]; has {
				t.Errorf("%s lists execution: tasks are not served per request yet", entry["name"])
			}
		}
		if got, want := strings.Join(names, ","), toolNames(t, e, viaRoomctl("dev")); got != want {
			t.Errorf("modern list %s, legacy list %s", got, want)
		}
	})
	t.Run("a tool call and a prompt carry resultType", func(t *testing.T) {
		_, out := modern(t, e, "tools/call", map[string]any{"name": "rooms_list", "arguments": map[string]any{}})
		res := result(t, out)
		if res["resultType"] != "complete" || res["content"] == nil || res["structuredContent"] == nil {
			t.Errorf("tools/call: %v", res)
		}
		_, out = modern(t, e, "prompts/get", map[string]any{"name": "inbox"})
		if result(t, out)["resultType"] != "complete" {
			t.Errorf("prompts/get: %v", out)
		}
	})
	t.Run("a legacy result carries none of it", func(t *testing.T) {
		_, out := rpc(t, e, viaRoomctl("dev"), "tools/list", nil)
		res := result(t, out)
		for _, k := range []string{"resultType", "ttlMs", "cacheScope"} {
			if _, has := res[k]; has {
				t.Errorf("a legacy tools/list carries %s", k)
			}
		}
	})
	t.Run("the call is counted under the modern generation", func(t *testing.T) {
		if !strings.Contains(scrape(t, e), `maku_mcp_calls_total{client="claude-code",generation="modern",outcome="ok",server="human",tool="rooms_list"} 1`+"\n") {
			t.Error("no modern count")
		}
	})
}

// Every refusal of a per-request request is a JSON-RPC error with the request's id, under the HTTP
// status the specification names.
func TestMCPModernRefusals(t *testing.T) {
	e := setup(t, mcpOn)
	for name, c := range map[string]struct {
		method  string
		params  map[string]any
		headers []string
		status  int
		code    int
	}{
		"a version header that disagrees with _meta": {"tools/list", nil, []string{"MCP-Protocol-Version", "2025-11-25"}, 400, mcpwire.HeaderMismatch},
		"no version header":                           {"tools/list", nil, []string{"MCP-Protocol-Version", ""}, 400, mcpwire.HeaderMismatch},
		"no Mcp-Method":                               {"tools/list", nil, []string{"Mcp-Method", ""}, 400, mcpwire.HeaderMismatch},
		"Mcp-Method names another method":             {"tools/list", nil, []string{"Mcp-Method", "tools/call"}, 400, mcpwire.HeaderMismatch},
		"no Mcp-Name on a tool call":                  {"tools/call", map[string]any{"name": "rooms_list"}, []string{"Mcp-Name", ""}, 400, mcpwire.HeaderMismatch},
		"Mcp-Name names another tool":                 {"tools/call", map[string]any{"name": "rooms_list"}, []string{"Mcp-Name", "room_fork"}, 400, mcpwire.HeaderMismatch},
		"initialize is gone":                          {"initialize", map[string]any{"protocolVersion": "2026-07-28"}, nil, 404, mcpwire.MethodNotFound},
		"ping is gone":                                {"ping", nil, nil, 404, mcpwire.MethodNotFound},
		"the 2025-11-25 task methods are not served":  {"tasks/get", map[string]any{"taskId": "x"}, nil, 404, mcpwire.MethodNotFound},
		"an unknown method":                           {"unknown/method", nil, nil, 404, mcpwire.MethodNotFound},
		"an unknown tool":                             {"tools/call", map[string]any{"name": "nope"}, nil, 200, mcpwire.InvalidParams},
	} {
		t.Run(name, func(t *testing.T) {
			code, out := modern(t, e, c.method, c.params, c.headers...)
			if code != c.status || rpcCode(out) != c.code || out["id"] != float64(1) {
				t.Fatalf("%d %v, want %d and %d with id 1", code, out, c.status, c.code)
			}
		})
	}
	t.Run("an unsupported version lists the served ones and echoes the asked one", func(t *testing.T) {
		h := viaRoomctl("dev", "MCP-Protocol-Version", "v999.0.0", "Mcp-Method", "server/discover")
		code, out := rpc(t, e, h, "server/discover", map[string]any{"_meta": modernMeta("v999.0.0")})
		data, _ := out["error"].(map[string]any)["data"].(map[string]any)
		if code != 400 || rpcCode(out) != mcpwire.UnsupportedProtocolVersion || out["id"] != float64(1) ||
			fmt.Sprint(data["supported"]) != "[2026-07-28 2025-11-25 2025-06-18]" || data["requested"] != "v999.0.0" {
			t.Fatalf("%d %v", code, out)
		}
	})
	t.Run("a modern header with no _meta is invalid params", func(t *testing.T) {
		h := viaRoomctl("dev", "MCP-Protocol-Version", "2026-07-28", "Mcp-Method", "tools/list")
		if code, out := rpc(t, e, h, "tools/list", map[string]any{}); code != 400 || rpcCode(out) != mcpwire.InvalidParams {
			t.Fatalf("%d %v", code, out)
		}
	})
	t.Run("a name in the base64 form is accepted", func(t *testing.T) {
		code, out := modern(t, e, "tools/call", map[string]any{"name": "rooms_list", "arguments": map[string]any{}},
			"Mcp-Name", "=?base64?cm9vbXNfbGlzdA==?=")
		if code != 200 || result(t, out)["resultType"] != "complete" {
			t.Fatalf("%d %v", code, out)
		}
	})
}

// The initialize-based generation is served as before, next to the new one.
func TestMCPLegacyIsUnchanged(t *testing.T) {
	e := setup(t, mcpOn)
	h := viaRoomctl("dev", "MCP-Protocol-Version", "2025-11-25")
	if code, out := rpc(t, e, h, "ping", nil); code != 200 || fmt.Sprint(out["result"]) != "map[]" {
		t.Fatalf("ping: %d %v", code, out)
	}
	if code, out := rpc(t, e, h, "server/discover", map[string]any{}); code != 200 || rpcCode(out) != mcpwire.MethodNotFound {
		t.Fatalf("server/discover on the legacy generation: %d %v", code, out)
	}
	if code, out := rpc(t, e, h, "unknown/method", nil); code != 200 || rpcCode(out) != mcpwire.MethodNotFound {
		t.Fatalf("an unknown legacy method keeps its 200: %d %v", code, out)
	}
}
```

In `internal/humanapi/mcp_test.go`, replace `TestMCPProtocolVersionHeader` (`:126-137`) with:

```go
// A version header /mcp does not serve, with no _meta, is the specification's own refusal: a
// dual-era client reads the supported list and retries, where it used to fall back to initialize.
func TestMCPProtocolVersionHeader(t *testing.T) {
	e := setup(t, mcpOn)
	code, out := rpc(t, e, viaRoomctl("dev", "MCP-Protocol-Version", "2025-03-26"), "ping", nil)
	data, _ := out["error"].(map[string]any)["data"].(map[string]any)
	if code != http.StatusBadRequest || rpcCode(out) != -32022 || out["id"] != float64(1) ||
		fmt.Sprint(data["supported"]) != "[2026-07-28 2025-11-25 2025-06-18]" || data["requested"] != "2025-03-26" {
		t.Fatalf("%d %v", code, out)
	}
	if code, _ := rpc(t, e, viaRoomctl("dev", "MCP-Protocol-Version", "2025-06-18"), "ping", nil); code != http.StatusOK {
		t.Fatalf("a served revision: %d", code)
	}
}
```

- [ ] **Step 2: Run them and see them fail.**

```bash
go test ./internal/humanapi -run 'TestMCPModern|TestMCPLegacyIsUnchanged|TestMCPProtocolVersionHeader' -race -count=1
```

Expected: FAIL. `TestMCPModernDiscover`: `400` (the old header refusal, `-32600`); `TestMCPProtocolVersionHeader`: `-32600` where `-32022` is wanted.

- [ ] **Step 3: Implement.** In `internal/humanapi/mcp.go`:

Replace the version block (`:30-35`):

```go
// mcpProtocols are the initialize-based MCP revisions /mcp serves, oldest first.
var mcpProtocols = []string{"2025-06-18", mcpTasks}

// mcpTasks is the first revision with tasks (F5).
const mcpTasks = "2025-11-25"

// mcpModern are the per-request revisions /mcp serves next to them: no initialize, the version in
// each request's _meta (mcpwire.Classify decides which generation a request is).
var mcpModern = []string{"2026-07-28"}

// mcpDiscoverMethod is the modern generation's discovery; mcpLegacyOnly are the methods it
// removed or moved out of the core, which a per-request request finds unknown.
const mcpDiscoverMethod = "server/discover"

var mcpLegacyOnly = []string{"initialize", "ping", "tasks/get", "tasks/result"}
```

In `mcp`, delete the header check (`:191-197`, the `if v := r.Header.Get("MCP-Protocol-Version")` block): `Classify` replaces it. Then replace everything from the rate limit to the end of the function (`:209-249`; slice 1's three observer lines stay directly above) with:

```go
	env, status, rerr := mcpwire.Classify(r.Header, req, mcpProtocols, mcpModern)
	if rerr != nil { // the request's own id: a modern client matches the refusal to its request
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		mcpwire.Write(w, req.ID, nil, rerr)
		return
	}
	modern := env.Generation == mcpwire.Modern
	if modern {
		w = mcpwire.Modern(w) // every result below carries resultType; the lists, their caching hints
	}
	if !s.mcpAllow(p.ID) {
		s.rejected(r.Context(), rejectRateLimited)
		mcpwire.Write(w, req.ID, nil, &mcpwire.Error{Code: mcpwire.InternalError, Message: "rate_limited: 10 requests a second, burst 20"})
		return
	}
	switch {
	case modern && slices.Contains(mcpLegacyOnly, req.Method), // removed by the per-request generation
		!modern && req.Method == mcpDiscoverMethod: // not a method of the initialize-based one
		mcpNoMethod(w, req, modern)
		return
	}
	switch req.Method {
	case mcpDiscoverMethod:
		s.mcpDiscover(w, req, p)
	case "initialize":
		s.mcpInitialize(w, req, p)
	case "ping":
		mcpwire.Write(w, req.ID, map[string]any{}, nil)
	case "tools/list":
		tools := []map[string]any{}
		for _, t := range s.mcpTools(p) {
			entry := map[string]any{"name": t.name, "description": t.description, "inputSchema": t.schema}
			if t.output != nil {
				entry["outputSchema"] = t.output
			}
			if t.tasks && !modern { // the 2025-11-25 task shape; per-request tasks are an extension
				entry["execution"] = map[string]string{"taskSupport": "optional"}
			}
			tools = append(tools, entry)
		}
		mcpwire.WriteList(w, req.ID, map[string]any{"tools": tools})
	case "tools/call":
		s.mcpCall(w, r, req, p)
	case "prompts/list":
		mcpPromptsList(w, req, p)
	case "prompts/get":
		mcpPromptsGet(w, req, p)
	case "tasks/get", "tasks/result":
		ctx, cancel := mcpContext(r)
		defer cancel()
		if req.Method == "tasks/get" {
			s.tasksGet(ctx, w, req, p)
		} else {
			s.tasksResult(ctx, w, req, p)
		}
	default:
		mcpNoMethod(w, req, modern)
	}
}
```

After `mcpInitialize` (`:251-272`), add:

```go
// mcpDiscover is server/discover, the per-request generation's discovery: the versions /mcp
// serves, what it can do for p, who it is, and the instructions initialize gives a legacy client.
// No tasks capability: the broker serves no per-request task yet.
func (s *Server) mcpDiscover(w http.ResponseWriter, req mcpwire.Request, p authn.Principal) {
	caps := map[string]any{"tools": map[string]bool{"listChanged": false}}
	if !p.Sponsored {
		caps["prompts"] = map[string]bool{"listChanged": false}
	}
	mcpwire.WriteList(w, req.ID, map[string]any{
		"supportedVersions": mcpwire.Supported(mcpProtocols, mcpModern),
		"capabilities":      caps,
		"_meta":             map[string]any{mcpwire.MetaServerInfo: map[string]string{"name": "maku-broker", "version": version.Version}},
		"instructions":      mcpInstructionsFor(p)})
}

// mcpNoMethod answers a method /mcp does not serve under the request's generation: -32601, under
// 404 for a per-request request (the specification's status for it) and 200 for a legacy one.
func mcpNoMethod(w http.ResponseWriter, req mcpwire.Request, modern bool) {
	if modern {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
	}
	mcpwire.Write(w, req.ID, nil, &mcpwire.Error{Code: mcpwire.MethodNotFound, Message: "method not found: " + req.Method})
}
```

In `mcpCall`, change the task branch's condition (`:308`) so a per-request request never starts a 2025-11-25 task:

```go
	if !mcpwire.IsModern(w) && len(c.Task) > 0 && string(c.Task) != "null" {
```

In `internal/humanapi/mcpprompts.go:108`, replace the list's write:

```go
	mcpwire.WriteList(w, req.ID, map[string]any{"prompts": list})
```

Update the file comment at `mcp.go:22-25`: after "as `maku mcp` relays it." add "It serves two protocol generations on the one route, decided per request: the initialize-based revisions, and 2026-07-28, where each request names its version in `_meta`."

- [ ] **Step 4: Run and see them pass, with the whole package.**

```bash
go test ./internal/humanapi -race -count=1
go test ./internal/maku ./internal/chat/... -race -count=1
```

Expected: all `ok`. `TestMCPInitialize` still answers `2025-11-25` to an `initialize` that asks `2026-07-28` (a client that opens with `initialize` chose the legacy generation), and `TestMCPMethods` still gets `-32601` for `server/discover` on a legacy request. `internal/maku` (the relay) and `internal/chat` (the Slack App's client) send a legacy header or none and are unaffected.

- [ ] **Step 5: Commit.**

```bash
git add internal/humanapi/mcp.go internal/humanapi/mcpprompts.go internal/humanapi/mcpmodern_test.go internal/humanapi/mcp_test.go
git commit -m "feat(humanapi): serve MCP 2026-07-28 on /mcp next to the initialize-based revisions"
```

---

## Task 6: the conformance test and its task target

**Files:**
- Create: `internal/humanapi/mcpconformance_test.go`
- Create: `internal/humanapi/testdata/mcp-conformance/2025-11-25.yaml`, `internal/humanapi/testdata/mcp-conformance/2026-07-28.yaml` (empty baselines here; Task 7 fills them)
- Modify: `taskfile.yaml` (after `intent:eval`, `:103-106`)

**Interfaces:**
- Consumes: `setup`, `mcpOn`, `headerAuth`, `viaRoomctl` (`ws_test.go:264,309`, `mcp_test.go:19-26`); `Server.Humans`, `Server.Now` (`server.go:292`); the pin from Task 1.
- Produces: `TestMCPConformance`, skipped unless `MAKU_MCP_CONFORMANCE=1`; `task mcp:conformance`.

- [ ] **Step 1: Write the test.** Create `internal/humanapi/mcpconformance_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/fanout"
)

// conformanceSuite is the official MCP conformance suite, by its exact npm version: the first
// line with requirement sets for both revisions. Bump it on purpose, with the baselines.
const conformanceSuite = "@modelcontextprotocol/conformance@0.2.0-alpha.12"

// conformanceRevisions are the requirement sets /mcp is held to, one per protocol generation.
var conformanceRevisions = []string{"2025-11-25", "2026-07-28"}

// openAuth admits every request as dev through maku's client: the suite cannot send a bearer, and
// what it checks is the wire, not who may use it. The token lasts the whole run.
type openAuth struct{}

func (openAuth) Authenticate(r *http.Request) (authn.Principal, error) {
	c := r.Clone(r.Context())
	c.Header = viaRoomctl("dev", "X-Test-TTL", "24h")
	return headerAuth{}.Authenticate(c)
}

// TestMCPConformance runs the official suite against a /mcp this test starts, once per revision,
// each at its own wire. A scenario or a check that fails without being in that revision's
// baseline fails the test, and so does one that is in the baseline and passes
// (testdata/README.md). It needs node and the network, so it runs only when asked:
// task mcp:conformance, and CI's mcp-conformance job.
func TestMCPConformance(t *testing.T) {
	if os.Getenv("MAKU_MCP_CONFORMANCE") != "1" {
		t.Skip("set MAKU_MCP_CONFORMANCE=1 (task mcp:conformance): the suite needs node and the network")
	}
	// The suite sends bursts; the per-principal limit is the broker's, not the protocol's. Each
	// reading of the clock is 200 ms later, so the bucket refills faster than the suite spends it.
	start := time.Now()
	var reads atomic.Int64
	e := setup(t, mcpOn, func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.Humans = openAuth{}
		s.Now = func() time.Time { return start.Add(time.Duration(reads.Add(1)) * 200 * time.Millisecond) }
	})
	for _, rev := range conformanceRevisions {
		t.Run(rev, func(t *testing.T) {
			baseline, err := filepath.Abs(filepath.Join("testdata", "mcp-conformance", rev+".yaml"))
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute)
			defer cancel()
			cmd := exec.CommandContext(ctx, "npx", "--yes", conformanceSuite, "server",
				"--url", e.ts.URL+"/mcp", "--requirements", rev,
				"--expected-failures", baseline, "--output-dir", t.TempDir())
			cmd.Dir = t.TempDir() // the suite writes results/ where it runs
			out, err := cmd.CombinedOutput()
			t.Logf("%s", out)
			if err != nil {
				t.Fatalf("%s against %s: %v (an unlisted failure, or a baseline entry that now passes)", conformanceSuite, rev, err)
			}
		})
	}
}
```

Create both baselines with no entry, so the first run shows everything that fails:

`internal/humanapi/testdata/mcp-conformance/2025-11-25.yaml`:

```yaml
# Expected failures of /mcp against the 2025-11-25 conformance requirements
# (TestMCPConformance). See ../README.md for what may be listed here.
server: []
```

`internal/humanapi/testdata/mcp-conformance/2026-07-28.yaml`:

```yaml
# Expected failures of /mcp against the 2026-07-28 conformance requirements
# (TestMCPConformance). See ../README.md for what may be listed here.
server: []
```

In `taskfile.yaml`, after the `intent:eval` task (`:103-106`), add:

```yaml
  mcp:conformance:
    desc: The official MCP conformance suite (pinned in internal/humanapi/mcpconformance_test.go) against /mcp, for 2025-11-25 and 2026-07-28, with each revision's expected-failures baseline (node, network; CI's mcp-conformance job, not part of check)
    cmds:
      - go test -race -count=1 -run '^TestMCPConformance$' -v ./internal/humanapi
    env:
      MAKU_MCP_CONFORMANCE: "1"
```

- [ ] **Step 2: See it skip without the switch, and run with it.**

```bash
go test ./internal/humanapi -run '^TestMCPConformance$' -race -count=1 -v
```

Expected: `--- SKIP: TestMCPConformance` with the message above, and `ok`. `task test` therefore never reaches the network.

```bash
task mcp:conformance
```

Expected: FAIL in both subtests, each printing the suite's report: the scenarios that need the reference fixture fail, and none is in a baseline yet. Keep both reports: they are Task 7's input. If instead `npx` itself fails (`npm error`, `command not found`), fix the environment (`mise install`) before going on; if the suite exits on an unknown option, go back to Task 1.

- [ ] **Step 3: Commit.**

```bash
git add internal/humanapi/mcpconformance_test.go internal/humanapi/testdata/mcp-conformance taskfile.yaml
git commit -m "test(humanapi): run the official MCP conformance suite against /mcp"
```

---

## Task 7: the baselines, from a real run

The suite drives its own reference fixture's tools, resources and prompts. `/mcp` is not that fixture, so some scenarios cannot pass; the baseline records exactly those, and nothing that is the protocol's.

**Files:**
- Modify: `internal/humanapi/testdata/mcp-conformance/2025-11-25.yaml`, `2026-07-28.yaml`
- Modify: `internal/humanapi/testdata/README.md` (append a section)
- Modify (only if a must-pass check fails): `internal/humanapi/mcp.go`, `internal/mcpwire/*.go`, with a test in `mcpmodern_test.go` or `generation_test.go`

- [ ] **Step 1: Sort every failure of the two reports into three kinds.** For each failing scenario, and for `server-stateless` and `caching` each failing check id (the left column of the report):

| Kind | How to tell | What to do |
|---|---|---|
| **Must pass** | It is in the list below | Fix the server, with a failing Go test first. Never baseline it |
| **Fixture** | The report shows it calling a tool, prompt or resource named `test_…`, or a resource URI of the suite's (`test://…`), that `/mcp` does not have | Baseline the scenario (or the check), reason `fixture` |
| **Not served** | It exercises a capability `/mcp` does not declare: resources, completion, logging, sampling, roots, elicitation, `subscriptions/listen`, list-changed notifications, the tasks extension, an SSE stream, Origin checks on a bearer-only server | Baseline it, reason `not-served: <capability>` |

Must pass, on `2026-07-28`:

- the scenarios `tools-list` and `prompts-list`;
- of `server-stateless`: `sep-2575-server-implements-discover`, `sep-2575-server-unsupported-version-error`, `sep-2575-http-server-unsupported-version-400`, `sep-2575-http-server-header-mismatch-400`, `sep-2575-http-server-method-not-found-404`, `sep-2575-http-server-method-not-found-404-initialize`, `sep-2575-http-server-method-not-found-404-ping`, `sep-2575-http-server-method-not-found-404-logging-setlevel`, `sep-2575-http-server-method-not-found-404-resources-subscribe`, `sep-2575-http-server-method-not-found-404-resources-unsubscribe`, `sep-2575-http-server-error-jsonrpc-id`, and the checks that a request missing `_meta`, its protocol version or its `clientCapabilities` is `400` with `-32602`, and that a request without `clientInfo` is served;
- of `caching`: the checks for `tools/list` and `prompts/list`, and, if any cacheable endpoint answered, `sep-2549-ttl-non-negative` and `sep-2549-cache-scope-valid`;
- `wire-schema-valid` in every scenario that is not baselined whole: a message `/mcp` sent that the specification's schema refuses is a defect of this slice.

Must pass, on `2025-11-25`: the scenarios `server-initialize`, `ping`, `tools-list`, `prompts-list`, and `wire-schema-valid` in each.

A failure that is none of the three kinds, or a must-pass check whose fix is not obvious from the report: stop and report it with the check's `checks.json` entry (under the test's output directory, printed in the log). Do not baseline it to get green.

- [ ] **Step 2: Fix what must pass.** For each, add a row to `TestMCPModernRefusals`/`TestMCPModernResults` (`internal/humanapi/mcpmodern_test.go`) or to `TestClassifyModern` (`internal/mcpwire/generation_test.go`) that reproduces the report's request and expected answer, see it fail, change the code, see it pass:

```bash
go test ./internal/mcpwire ./internal/humanapi -run 'Classify|MCPModern|MCPLegacy' -race -count=1
```

Expected: `ok` for both packages after each fix.

- [ ] **Step 3: Write the baselines.** One entry per line, the scenario (or `scenario:check-id`, with no space after the colon) and its reason as a comment. The shape, with the entries a non-fixture server is expected to need on `2026-07-28` (keep only those the run reported as failing; add any other failure Step 1 sorted as fixture or not-served):

```yaml
# Expected failures of /mcp against the 2026-07-28 conformance requirements
# (TestMCPConformance). See ../README.md for what may be listed here.
server:
  - completion-complete                      # not-served: completion
  - tools-call-simple-text                   # fixture
  - tools-call-image                         # fixture
  - tools-call-audio                         # fixture
  - tools-call-embedded-resource             # fixture
  - tools-call-mixed-content                 # fixture
  - tools-call-error                         # fixture
  - tools-call-with-progress                 # fixture
  - server-sse-multiple-streams              # not-served: SSE streams
  - resources-list                           # not-served: resources
  - resources-read-text                      # not-served: resources
  - resources-read-binary                    # not-served: resources
  - resources-templates-read                 # not-served: resources
  - sep-2164-resource-not-found              # not-served: resources
  - prompts-get-simple                       # fixture
  - prompts-get-with-args                    # fixture
  - prompts-get-embedded-resource            # fixture
  - prompts-get-with-image                   # fixture
  - input-required-result-basic-elicitation  # fixture
```

and so on for each `input-required-result-*` scenario the run reports (all drive fixture tools), `dns-rebinding-protection` if it fails (`not-served: Origin checks on a bearer-only server`), and the per-check entries of `server-stateless` and `caching` that Step 1 sorted as fixture or not-served, for example:

```yaml
  - caching:sep-2549-resources-read-caching-hints   # not-served: resources
```

`2025-11-25.yaml` is built the same way from its own report; its `tools-call-*`, `resources-*`, `prompts-get-*`, `completion-complete`, `logging-set-level`, `elicitation-*` and `server-sse-multiple-streams` scenarios are the expected fixture and not-served entries.

Two rules the suite enforces: an entry that passes fails the run (a stale baseline), so list only what the report shows failing; and a scenario cannot be listed both whole and per check.

- [ ] **Step 4: Document the baselines.** Append to `internal/humanapi/testdata/README.md`:

```markdown
## `mcp-conformance/<revision>.yaml`

The expected-failures baselines `TestMCPConformance` hands the official MCP conformance suite
(`@modelcontextprotocol/conformance`, pinned in `mcpconformance_test.go`), one per requirement set.
The suite drives its own reference server's tools, prompts and resources, which `/mcp` does not
have, so the scenarios that need them are listed here; the suite then fails on any failure that is
not listed, and on any entry that passes.

An entry carries its reason as a comment, one of two:

- `fixture`: the scenario calls a tool, prompt or resource of the suite's reference server.
- `not-served: <capability>`: `/mcp` does not declare that capability (resources, completion,
  an SSE stream, the tasks extension, …).

Nothing else is listed. A check of the protocol itself (discovery, the version and header
refusals, the method-not-found statuses, the list results' caching hints, `wire-schema-valid`) is
fixed in the server, never baselined. When `/mcp` starts serving a capability, its entries start
passing and the suite asks for their removal.

To change the pin: bump `conformanceSuite`, run `task mcp:conformance`, and reconcile both files
with what the new version reports, under the same two reasons.
```

- [ ] **Step 5: Run and see it pass, twice.**

```bash
task mcp:conformance && task mcp:conformance
```

Expected: `--- PASS: TestMCPConformance/2025-11-25`, `--- PASS: TestMCPConformance/2026-07-28` and `ok`, both times (a second run proves no check is flaky against the test's clock).

- [ ] **Step 6: Commit.**

```bash
git add internal/humanapi/testdata internal/humanapi/mcp.go internal/humanapi/mcpmodern_test.go internal/mcpwire
git commit -m "test(humanapi): baseline the conformance scenarios /mcp does not serve"
```

(If Step 2 changed server code, commit those fixes first, one per defect, as `fix(humanapi): …` or `fix(mcpwire): …`, and this commit holds the baselines and the README alone.)

---

## Task 8: the required CI step

**Files:**
- Modify: `.github/workflows/ci.yaml:118-135` (a new job before `check`, and `check` itself)
- Modify: `.github/workflows/release.yaml:68-85` (a new job before `gate`, and `gate` itself)
- Modify: `AGENTS.md:32`, `CONTRIBUTING.md:24-28`

No Go test: the workflow is checked by its run on the pull request.

- [ ] **Step 1: Add the job to `ci.yaml`.** Insert before the `# The required check` comment (`:120`):

```yaml
  # The official MCP conformance suite against /mcp, for both protocol generations
  # (task mcp:conformance): its own runner, since it needs npm's registry.
  mcp-conformance:
    runs-on: ubuntu-latest
    timeout-minutes: 20
    permissions:
      contents: read
    steps:
      - uses: actions/checkout@fbc6f3992d24b796d5a048ff273f7fcc4a7b6c09 # v5.1.0
        with:
          persist-credentials: false
      - uses: jdx/mise-action@5228313ee0372e111a38da051671ca30fc5a96db # v3.6.3
      - name: The Go caches, outside the checkout
        run: |
          {
            echo "GOCACHE=$HOME/.cache/go-build"
            echo "GOMODCACHE=$HOME/go/pkg/mod"
          } >> "$GITHUB_ENV"
      # check-test's cache, read only: main's pushes write it there.
      - uses: actions/cache/restore@55cc8345863c7cc4c66a329aec7e433d2d1c52a9 # v6.1.0
        with:
          path: |
            ~/.cache/go-build
            ~/go/pkg/mod
          key: go-test-${{ runner.os }}-${{ hashFiles('go.sum', 'mise.toml') }}-${{ github.sha }}
          restore-keys: |
            go-test-${{ runner.os }}-${{ hashFiles('go.sum', 'mise.toml') }}-
            go-test-${{ runner.os }}-
      - run: task mcp:conformance
```

Replace the `check` job (`:122-135`) with:

```yaml
  # The required check: `task check`, every slice of it, and the MCP conformance suite. It runs
  # whatever its needs did, so a failed or skipped slice fails it rather than skipping it (a skipped
  # required check would pass).
  check:
    if: ${{ !cancelled() }}
    needs: [check-static, check-test, mcp-conformance]
    runs-on: ubuntu-latest
    timeout-minutes: 5
    permissions: {}
    steps:
      - env:
          STATIC: ${{ needs.check-static.result }}
          TEST: ${{ needs.check-test.result }}
          CONFORMANCE: ${{ needs.mcp-conformance.result }}
        run: |
          echo "check-static: $STATIC, check-test: $TEST, mcp-conformance: $CONFORMANCE"
          [[ $STATIC == success && $TEST == success && $CONFORMANCE == success ]]
```

Joining the existing required `check` makes the suite required with no change to the repository ruleset. Leave `go-cache-cleanup`'s `needs` (`:140`) as it is: the new job saves no cache.

- [ ] **Step 2: Add it to `release.yaml`.** Insert before the `# Run even after a failed dependency` comment (`:68`):

```yaml
  # The MCP conformance suite, before anything is pushed (task mcp:conformance).
  gate-conformance:
    runs-on: ubuntu-latest
    timeout-minutes: 30
    permissions:
      contents: read
    steps:
      - uses: actions/checkout@fbc6f3992d24b796d5a048ff273f7fcc4a7b6c09 # v5.1.0
        with:
          persist-credentials: false
      - uses: jdx/mise-action@5228313ee0372e111a38da051671ca30fc5a96db # v3.6.3
        with:
          cache: false
      - run: task mcp:conformance
```

and change `gate` (`:71-85`): `needs: [gate-static, gate-test, gate-harness, gate-conformance]`, add `CONFORMANCE: ${{ needs.gate-conformance.result }}` to its `env`, and replace its script with:

```yaml
        run: |
          echo "gate-static: $STATIC, gate-test: $TEST, gate-harness: $HARNESS, gate-conformance: $CONFORMANCE"
          [[ $STATIC == success && $TEST == success && $HARNESS == success && $CONFORMANCE == success ]]
```

- [ ] **Step 3: Say so where the gate is described.**

`AGENTS.md:32`, replace the sentence with:

```markdown
CI's required `check` job joins the same steps, run as `task check:static` and three `task test:shard` slices, with `mcp-conformance` (`task mcp:conformance`: the official MCP conformance suite against `/mcp`, which needs npm's registry and so stays out of `task check`); `analyze` (CodeQL) and `harness-test` are the other required checks.
```

`CONTRIBUTING.md:26-28`, replace "CI runs the same steps on four runners, `check-static` (`task check:static`, all but the tests) and three disjoint slices of the tests (`check-test`, `task test:shard`), joined by the required `check` job." with:

```markdown
CI runs the same steps on four runners, `check-static`
(`task check:static`, all but the tests) and three disjoint slices of the tests (`check-test`,
`task test:shard`), and a fifth runs the official MCP conformance suite against `/mcp`
(`mcp-conformance`, `task mcp:conformance`: run it yourself after a change to `internal/mcpwire`
or `internal/humanapi/mcp*.go`). The required `check` job joins all five.
```

- [ ] **Step 4: Check the files.**

```bash
yq '.jobs.check.needs | join(",")' .github/workflows/ci.yaml
yq '.jobs.gate.needs | join(",")' .github/workflows/release.yaml
yq '.jobs."mcp-conformance".steps[-1].run' .github/workflows/ci.yaml
task docs
```

Expected: `check-static,check-test,mcp-conformance`; `gate-static,gate-test,gate-harness,gate-conformance`; `task mcp:conformance`; and `task docs` exits 0.

- [ ] **Step 5: Commit.**

```bash
git add .github/workflows/ci.yaml .github/workflows/release.yaml AGENTS.md CONTRIBUTING.md
git commit -m "ci: require the MCP conformance suite for both protocol generations"
```

---

## Task 9: the API reference

**Files:**
- Modify: `website/content/docs/reference/api.md:860-867` (the second paragraph of `### POST /mcp`)

- [ ] **Step 1: Replace the paragraph** that starts "It keeps no session:" (`:860-867`) with:

```markdown
It keeps no session: each `POST` holds one JSON-RPC message and gets its answer as JSON, so either
replica answers any request. No `GET` stream and no `DELETE` (`405`), no batch, a body of at most
128 KiB (`413`). A notification is `202`. Each person makes 10 requests a second, burst 20, per
replica; past it, `-32603 rate_limited`. `tools/list` comes in one fixed order on every request:
`task`, `inbox`, `handoff`, then the other tools as listed below.

It serves two generations of the protocol on the one route, decided per request:

| | Initialize-based | Per request |
|---|---|---|
| Revisions | `2025-06-18`, `2025-11-25` | `2026-07-28` |
| A request is one when | it carries no protocol version in `params._meta`, and no `MCP-Protocol-Version` header or one of these two | `params._meta["io.modelcontextprotocol/protocolVersion"]` names a version, or the header names any other |
| Opens with | `initialize` (any other asked revision gets the newest of the two) | nothing; `server/discover` answers the versions, the capabilities, the server's identity and its instructions |
| Methods | `initialize`, `ping`, `tools/list`, `tools/call`, `prompts/list`, `prompts/get`, `tasks/get`, `tasks/result` | `server/discover`, `tools/list`, `tools/call`, `prompts/list`, `prompts/get` |
| An unknown method | `-32601`, HTTP `200` | `-32601`, HTTP `404` (`initialize`, `ping` and the task methods included) |
| Results | as each method defines them | each carries `resultType`; `server/discover` and the lists also carry `ttlMs` (60000) and `cacheScope: "private"` |

A per-request request also carries `io.modelcontextprotocol/clientCapabilities` in `_meta` (without
it, or without the version: `-32602`, HTTP `400`) and mirrors its body in three headers:
`MCP-Protocol-Version` (the `_meta` version), `Mcp-Method` (the method) and, on `tools/call` and
`prompts/get`, `Mcp-Name` (the name, plain or as `=?base64?…?=`). A header that is missing or
disagrees with the body is `-32020`, HTTP `400`. A version `/mcp` does not serve is `-32022`, HTTP
`400`, with `data.supported` (the three revisions, newest first) and `data.requested`.

`room_tail` and `run_create` run as tasks on `2025-11-25` only.
```

- [ ] **Step 2: Check and commit.**

```bash
task docs && task site:check
git add website/content/docs/reference/api.md
git commit -m "docs(api): the two protocol generations of /mcp"
```

Expected: both exit 0. If `task docs` reports the page's word ceiling, shorten the table's cells, not the ceiling.

---

## Task 10: the gate

- [ ] **Step 1: Run the whole gate, then the suite.**

```bash
task check
task mcp:conformance
```

Expected: both exit 0. `task check` does not run the suite (it skips without `MAKU_MCP_CONFORMANCE`), so the second command is the evidence for it.

- [ ] **Step 2: Confirm what the slice promises.**

```bash
go test ./internal/humanapi -run 'TestMCPModern|TestMCPLegacyIsUnchanged|TestHumanToolListOrderIsFixed' -race -count=1 -v
git diff origin/main --stat -- internal/mcp go.mod go.sum
```

Expected: every subtest passes; the diff is empty: `:8090` is untouched and no dependency was added.

- [ ] **Step 3: Leave the tree clean.**

```bash
git status --short
```

Expected: no output (the suite's results went to the test's temporary directories). Do not push: the pull request is opened by whoever dispatched this plan, citing both commands' exit codes.

---

## Self-review (done while writing)

| Spec line (Protocol generations, D10) | Task |
|---|---|
| `/mcp` stays one `POST`, one message, no session, no GET stream | 5 (the route and its `405` are untouched) |
| 2025-06-18 and 2025-11-25 "as today" | 5 (`TestMCPLegacyIsUnchanged`, the existing tests) |
| 2026-07-28 recognised by `_meta` version, with `Mcp-Method` and `Mcp-Name` | 2 (`Classify`), 5 |
| No `initialize`; `server/discover` answers versions, capabilities and identity | 5 (`mcpDiscover`, `mcpLegacyOnly`) |
| Every result carries `resultType` | 3 (`Modern`, `Write`) |
| List results carry `ttlMs` and `cacheScope: "private"` | 3 (`WriteList`), 5 (tools, prompts, discover) |
| `HeaderMismatch` -32020; `UnsupportedProtocolVersion` -32022 with the supported list | 2 |
| `tools/list` in one fixed order, on both generations | 3 (`ToolOrder`, `Ordered`), 4 |
| Decided per request in `internal/mcpwire`, reusable by `internal/mcp` unchanged | 2, 3 (nothing in them names `humanapi`) |
| The official suite, against a broker the test starts, both generations, required in CI | 1, 6, 7, 8 |
| `instructions` served on `server/discover` (Guidance, D9, first half) | 5 |
