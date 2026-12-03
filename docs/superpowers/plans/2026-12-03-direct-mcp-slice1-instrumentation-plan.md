# Direct MCP, slice 1: metrics and spans on both MCP servers — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Every MCP tool call on the humans' `POST /mcp` (`:8080`) and on the runs' `:8090` is counted in `maku_mcp_calls_total`, timed in `maku_mcp_call_duration_seconds` and traced as a span `mcp <method> <tool>`, with no change to what either server answers.

**Architecture:** `internal/mcpwire` learns to read a request's `_meta` (protocol version, client name, W3C trace context) and names its generation. A new leaf package, `internal/mcpobs`, turns one request into one span and, for a tool call, one count and one duration; both servers call it at the one place they dispatch. The broker gets its first tracer provider (`tracing.otlpEndpoint`, OTLP/gRPC, off when empty), wired in `internal/app` and valued in `charts/maku` as `broker.tracing`.

**Tech Stack:** Go 1.27 (stdlib `testing`), OpenTelemetry Go v1.47 (`otel/trace`, `otel/propagation`, `otel/sdk/trace`, `otel/sdk/trace/tracetest`, `otlptracegrpc`: all already in `go.mod`), the Prometheus exporter in `internal/metrics`, Helm 4 + yq/jq render tests, Hugo docs.

**Spec:** [`docs/superpowers/specs/2026-12-03-direct-mcp-connection-design.md`](../specs/2026-12-03-direct-mcp-connection-design.md), section "Observability (D13)" and slice 1 of "Slices". Decisions D1–D14 are fixed.

## Global Constraints

- stdlib `testing` only: no testify, gomock or mockery; hand-written fakes; table-driven `t.Run` with behaviour names.
- TDD: the failing test first, then the least code that passes it. `-race` on every `go test`.
- `task check` must exit 0 at the end (Docker running for the store tests). Lint through `task lint`, never a bare `golangci-lint run`.
- Every new `.go` file starts with `// SPDX-License-Identifier: Apache-2.0`.
- No `fmt.Print*`, `log.*`, `slog.Default()` in library code; `ctx context.Context` first; never store a context in a struct; errors wrap with `%w`.
- Injectable clock: `Now func() time.Time`; no `time.Sleep` outside tests.
- Label values are bounded: `client` is the allow-list `claude-code`, `opencode`, `codex`, `gemini-cli`, `cursor`, `copilot`, `maku`, `other` (spec D13); a tool name, a method or a client string the caller sent never reaches a label or a span name unmapped.
- Spans carry ids and codes only (AGENTS.md "Observability"): tool, outcome, client, generation, room id. Never arguments, results, a header value or an error's text.
- Instruments are created without the `maku_` prefix: `metrics.MakuName` adds it on scrape (`internal/metrics/metrics.go:72`).
- `maku_rooms_human_mcp_calls_total` keeps being emitted, unchanged, by this slice.
- `:8090`'s behaviour is otherwise unchanged (D13): no new method, status or result field.
- Reader pages under `website/content/docs` pass `task docs`: no design ids (`D13`), no cluster names, no status tags.
- Never run a command with `HOME=...` or `env -i`.
- Commits in English, conventional style, one concern each, with no `Co-Authored-By` and no "Generated with" line.

---

## Verified before planning (read in the code)

| Question | Answer |
|---|---|
| Where metrics are declared | `internal/metrics/metrics.go`: `Set` (`:170`) holds the instruments, `New(meter)` (`:287`) creates them, each with `check(err)`. Closed label vocabularies are package maps next to `closed()` (`:540-566`); a method such as `KnowledgeCall` (`:555`) is the only way a caller spells a label. |
| How `rooms_human_mcp_calls_total` is declared | `s.MCPCalls, err = meter.Int64Counter("rooms_human_mcp_calls_total", …)` (`:324`), exported field `MCPCalls` (`:193`), incremented only by `humanapi.(*Server).mcpCounted` (`internal/humanapi/mcp.go:373`) with `tool` and `outcome` (`ok`, `refused`, `error`). |
| How the `maku_` prefix is applied | Not in the instrument name. `MakuName` (`:72`) maps a family name by prefix (`rooms_`, `needs_`, `intake_`, `intent_`, `revision_`, `slack_`, `learning_`, `agent_factory_`) and `makuGatherer` renames on every scrape. A name with no case keeps its own: `mcp_calls_total` would be served bare, so this plan adds an `mcp_` case. |
| Where both servers dispatch | Humans: `(*Server).mcp` (`internal/humanapi/mcp.go:177`), tool calls in `mcpCall` (`:275`), every tool outcome through `mcpCounted` (`mcp.go:336,342,346`, `mcptasks.go:135,233,339`). Runs: `(*Server).ServeHTTP` (`internal/mcp/server.go:275`), tool calls in `call` (`:363`); nothing counts a run's call today (only refusals, through `OnReject`). |
| Whether the broker has a tracer provider | No. Only the factory does: `taskSink` (`internal/app/factory.go:1281`) builds `tracing.NewOTLP` (`internal/factory/tracing/tracing.go:124`, OTLP/gRPC, plaintext, `host:port`) from `tracing.otlpEndpoint`, and the rooms client starts client spans and injects `traceparent` (`internal/factory/rooms/client.go:712,758`). `serveBroker` (`internal/app/broker.go:275`) builds none, and `internal/config.Config` (`config.go:912`) has no tracing key. |
| How runs get their collector | `charts/maku` value `runController.tracing.{otlpEndpoint, collector}` (`values.yaml:421`), an OTLP/HTTP URL the harness exports to. The broker's own egress to a named in-cluster endpoint follows another shape already: `broker.roomTools.knowledge.networkPolicy.{to, port}` rendered by `ap.knowledge` (`templates/_helpers.tpl:269`) into `broker-cnp.yaml` and `broker-netpol.yaml`. |
| How chart config is proven loadable | `charts/maku/tests/render.sh` extracts the rendered `config.yaml` and runs `go run ./tests/loadconfig <case> <file>` (`tests/loadconfig/main.go`), the broker's real `config.Load`. |
| Who identifies as what | `maku mcp` relays the client's `initialize` (`internal/maku/mcp.go:195-215`); the run harness sends `clientInfo.name: "agent-run"` (`images/maku-harness/agent_run.py:700`). |

## Interpretations of the spec

1. **What is counted.** `maku_mcp_calls_total` and the histogram count `tools/call` requests that were decoded and passed authentication, plus a task read that fails (`tasks/get`, `tasks/result`), which the existing counter already counts under its tool. `initialize`, `tools/list`, `prompts/*` and `ping` get a span and no count. A request refused before its JSON-RPC message is read (401, 403, 429 on `:8090`, 413) stays where it is today, in `maku_rooms_rejected_actions_total`.
2. **Outcomes.** `ok`: a result. `refused`: the tool's or the server's refusal the model reads (`/mcp`: a `toolError`, a planner refusal, a room read's; `:8090`: `not_permitted`). `tool_error`: the call ran and failed (`/mcp`: "unavailable"; `:8090`: every `failure()` text). `protocol_error`: the JSON-RPC answer was an error (unknown tool, bad params, a task on a tool that runs none, `/mcp`'s rate limit).
3. **`tool`.** The server's own name once the call resolved one; `unknown` otherwise. Never the string the client sent.
4. **`generation`.** `legacy` (no `_meta` protocol version: the initialize-based revisions) or `modern` (`_meta["io.modelcontextprotocol/protocolVersion"]` present), the specification's own two terms. `/mcp` still refuses 2026-07-28 in this slice (slice 2 serves it), so it reports `legacy` only until then.
5. **`client` on a request with no `clientInfo`.** Neither server keeps a session, and an initialize-based client names itself only on `initialize`. The order is: `_meta["io.modelcontextprotocol/clientInfo"].name`, then `params.clientInfo.name` on `initialize`, then the first product token of `User-Agent`, each through the same allow-list. Closest faithful reading of "the `clientInfo.name` mapped to a fixed allow-list".
6. **`maku_mcp_waits_total` and `maku_mcp_questions_total`** are declared, registered and given their recording methods here, because `metrics.New` is where every instrument is made and the reference page lists what a scrape can hold. **Nothing increments them in this slice: their call sites are slice 4** (`wait` and the planner question on the broker).
7. **The broker's collector value** is `broker.tracing.otlpEndpoint` (the key runs and the factory use) with `broker.tracing.networkPolicy.{to, port}`, the peer shape the broker's other named egress (`roomTools.knowledge`) already has. The endpoint is `host:port` over OTLP/gRPC, the exporter the repository already links and the form `maku-factory.config.tracing.otlpEndpoint` takes, so the factory and the broker take the same value.

---

## File Structure

| File | Change | Responsibility |
|---|---|---|
| `internal/mcpwire/meta.go` | Create | `Meta`, `ReadMeta`, `Generation`: what one request says about itself |
| `internal/mcpwire/meta_test.go` | Create | its table |
| `internal/metrics/mcp.go` | Create | the four `mcp_*` instruments, their closed vocabularies, `MCPCall`, `MCPWait`, `MCPQuestion` |
| `internal/metrics/mcp_test.go` | Create | names, labels, buckets, bounded values |
| `internal/metrics/metrics.go` | Modify | `MakuName`'s `mcp_` case; `Set` fields; `New` calls `registerMCP` |
| `internal/metrics/metrics_test.go` | Modify | `TestMakuName` rows |
| `internal/mcpobs/mcpobs.go` | Create | `Observer`, `Call`, `From`, `Client`: one request's span and count |
| `internal/mcpobs/mcpobs_test.go` | Create | span name, parent, attributes, counting rule, client allow-list |
| `internal/humanapi/server.go` | Modify | `Server.MCPObserver` |
| `internal/humanapi/mcp.go` | Modify | start and end the call in `mcp`, name the tool in `mcpCall`, settle in `mcpCounted` |
| `internal/humanapi/mcpobs_test.go` | Create | `/mcp` end to end: both counters, the histogram, the spans |
| `internal/humanapi/ws_test.go` | Modify | `setup` gives the test server an observer |
| `internal/mcp/server.go` | Modify | `Server.Observer`; start, settle and end in `ServeHTTP` and `call` |
| `internal/mcp/observe_test.go` | Create | `:8090` outcomes and span |
| `internal/config/config.go` | Modify | `Config.Tracing`, its validation |
| `internal/config/config_test.go` | Modify | `TestTracing` |
| `internal/app/tracing.go` | Create | `brokerTracing`, `mcpObserver` |
| `internal/app/tracing_test.go` | Create | off, on, shutdown |
| `internal/app/broker.go` | Modify | build the provider, hand both servers their observer |
| `charts/maku/values.yaml`, `values.schema.json` | Modify | `broker.tracing` |
| `charts/maku/templates/_helpers.tpl` | Modify | `ap.brokerTracing` |
| `charts/maku/templates/broker-config.yaml`, `broker-cnp.yaml`, `broker-netpol.yaml` | Modify | the config key and the egress rule |
| `charts/maku/tests/render.sh`, `tests/loadconfig/main.go` | Modify | render and load assertions |
| `internal/install/schema/maku.json` | Regenerate | `task install:schemas` |
| `website/content/docs/reference/metrics.md`, `reference/config.md`, `install/observability.md` | Modify | the series, the key, the emitter |
| `AGENTS.md` | Modify | the package map row and the Observability section |

---

## Task 1: `mcpwire` reads a request's `_meta`

**Files:**
- Create: `internal/mcpwire/meta.go`
- Test: `internal/mcpwire/meta_test.go`

**Interfaces:**
- Consumes: `mcpwire.Request` (`internal/mcpwire/mcpwire.go:59`).
- Produces: `const MetaProtocolVersion, MetaClientInfo, MetaClientCapabilities, MetaTraceparent, MetaTracestate`; `type Generation string` with `Legacy`, `Modern`; `type Meta struct{ ProtocolVersion, ClientName, Traceparent, Tracestate string }`; `func ReadMeta(req Request) Meta`; `func (m Meta) Generation() Generation`.

- [ ] **Step 1: Write the failing test.** Create `internal/mcpwire/meta_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package mcpwire

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestReadMeta(t *testing.T) {
	const tp = "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"
	for name, c := range map[string]struct {
		method, params string
		want           Meta
		gen            Generation
	}{
		"no params is a legacy request": {"tools/list", ``, Meta{}, Legacy},
		"null params":                   {"tools/list", `null`, Meta{}, Legacy},
		"params that are no object":     {"tools/list", `[1]`, Meta{}, Legacy},
		"initialize names the client": {"initialize", `{"protocolVersion":"2025-11-25","clientInfo":{"name":"claude-code","version":"2.1"}}`,
			Meta{ClientName: "claude-code"}, Legacy},
		"clientInfo outside initialize is not read": {"tools/call", `{"name":"task","clientInfo":{"name":"claude-code"}}`, Meta{}, Legacy},
		"a per-request version is the modern generation": {"tools/call",
			`{"name":"task","_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientInfo":{"name":"opencode","version":"1"},"io.modelcontextprotocol/clientCapabilities":{}}}`,
			Meta{ProtocolVersion: "2026-07-28", ClientName: "opencode"}, Modern},
		"_meta's client wins over initialize's": {"initialize",
			`{"clientInfo":{"name":"a"},"_meta":{"io.modelcontextprotocol/clientInfo":{"name":"b"}}}`, Meta{ClientName: "b"}, Legacy},
		"trace context rides in _meta": {"tools/call", `{"name":"task","_meta":{"traceparent":"` + tp + `","tracestate":"k=v"}}`,
			Meta{Traceparent: tp, Tracestate: "k=v"}, Legacy},
		"a traceparent that is not 55 bytes is dropped": {"tools/call", `{"_meta":{"traceparent":"00-abc-def-01","tracestate":"k=v"}}`, Meta{}, Legacy},
		"an oversized tracestate is dropped":           {"tools/call", `{"_meta":{"traceparent":"` + tp + `","tracestate":"` + strings.Repeat("a", 513) + `"}}`, Meta{Traceparent: tp}, Legacy},
		"a version that is no string is no version":    {"tools/call", `{"_meta":{"io.modelcontextprotocol/protocolVersion":7}}`, Meta{}, Legacy},
	} {
		t.Run(name, func(t *testing.T) {
			got := ReadMeta(Request{JSONRPC: "2.0", ID: json.RawMessage(`1`), Method: c.method, Params: json.RawMessage(c.params)})
			if got != c.want || got.Generation() != c.gen {
				t.Fatalf("ReadMeta = %+v (%s), want %+v (%s)", got, got.Generation(), c.want, c.gen)
			}
		})
	}
}
```

- [ ] **Step 2: Run it and see it fail.**

```bash
go test ./internal/mcpwire -run TestReadMeta -race -count=1
```

Expected: build failure, `undefined: Meta`, `undefined: ReadMeta`, `undefined: Legacy`.

- [ ] **Step 3: Implement.** Create `internal/mcpwire/meta.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package mcpwire

import "encoding/json"

// The _meta keys a request may carry: the per-request ones of MCP 2026-07-28, and the W3C trace
// context keys MCP reserves for OpenTelemetry propagation.
const (
	MetaProtocolVersion    = "io.modelcontextprotocol/protocolVersion"
	MetaClientInfo         = "io.modelcontextprotocol/clientInfo"
	MetaClientCapabilities = "io.modelcontextprotocol/clientCapabilities"
	MetaTraceparent        = "traceparent"
	MetaTracestate         = "tracestate"
)

// Generation is how a request declares its protocol, decided per request: Legacy for the
// initialize-based revisions, which carry no version of their own, and Modern for a request that
// names its version in _meta (2026-07-28 and later).
type Generation string

// The two generations, in the specification's own terms.
const (
	Legacy Generation = "legacy"
	Modern Generation = "modern"
)

// traceparentLen is a version-00 W3C traceparent; maxTracestate is the least a vendor must keep.
const (
	traceparentLen = 55
	maxTracestate  = 512
)

// Meta is what one request says about itself. Every field is the caller's own text: map it before
// it reaches a label, a span or a log.
type Meta struct {
	// ProtocolVersion is _meta's per-request version; "" on a legacy request.
	ProtocolVersion string
	// ClientName is _meta's clientInfo.name, else initialize's params.clientInfo.name.
	ClientName string
	// Traceparent and Tracestate are _meta's W3C trace context; a malformed pair is dropped.
	Traceparent, Tracestate string
}

// Generation is Modern when the request named its protocol version, else Legacy.
func (m Meta) Generation() Generation {
	if m.ProtocolVersion != "" {
		return Modern
	}
	return Legacy
}

// ReadMeta reads req's params._meta, and initialize's clientInfo. Params that are absent, null or
// no object read as the zero Meta: the method's own handler refuses them, not this.
func ReadMeta(req Request) Meta {
	var p struct {
		Meta       map[string]json.RawMessage `json:"_meta"`
		ClientInfo struct {
			Name string `json:"name"`
		} `json:"clientInfo"`
	}
	if len(req.Params) == 0 || json.Unmarshal(req.Params, &p) != nil {
		return Meta{}
	}
	str := func(key string) string {
		var s string
		_ = json.Unmarshal(p.Meta[key], &s) // absent or no string: ""
		return s
	}
	var m Meta
	if req.Method == "initialize" {
		m.ClientName = p.ClientInfo.Name
	}
	var ci struct {
		Name string `json:"name"`
	}
	if json.Unmarshal(p.Meta[MetaClientInfo], &ci) == nil && ci.Name != "" {
		m.ClientName = ci.Name
	}
	m.ProtocolVersion = str(MetaProtocolVersion)
	if tp := str(MetaTraceparent); len(tp) == traceparentLen {
		m.Traceparent = tp
		if ts := str(MetaTracestate); len(ts) <= maxTracestate {
			m.Tracestate = ts
		}
	}
	return m
}
```

- [ ] **Step 4: Run it and see it pass.**

```bash
go test ./internal/mcpwire -race -count=1
```

Expected: `ok  	github.com/Smana/maku/internal/mcpwire`.

- [ ] **Step 5: Commit.**

```bash
git add internal/mcpwire/meta.go internal/mcpwire/meta_test.go
git commit -m "feat(mcpwire): read a request's _meta and name its generation"
```

---

## Task 2: the four `maku_mcp_*` instruments

**Files:**
- Create: `internal/metrics/mcp.go`, `internal/metrics/mcp_test.go`
- Modify: `internal/metrics/metrics.go:72-106` (`MakuName`), `:215-217` (`Set`, after `knowledgeCalls`), `:382-384` (`New`, after the `rooms_knowledge_calls_total` block)
- Modify: `internal/metrics/metrics_test.go:341-351` (`TestMakuName`'s table)

**Interfaces:**
- Consumes: `closed(set map[string]bool, v string) string` (`metrics.go:560`), `scrape(t, h)` (`metrics_test.go:23`), `NewExporter`, `New`.
- Produces: `func (s *Set) MCPCall(ctx context.Context, server, tool, outcome, client, generation string, seconds float64)`; `func (s *Set) MCPWait(ctx context.Context, mode, outcome string)`; `func (s *Set) MCPQuestion(ctx context.Context, mode, outcome string)`. Served families: `maku_mcp_calls_total`, `maku_mcp_call_duration_seconds`, `maku_mcp_waits_total`, `maku_mcp_questions_total`.

- [ ] **Step 1: Write the failing tests.** Create `internal/metrics/mcp_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package metrics

import (
	"strings"
	"testing"
)

// The spec's series are maku_mcp_*: MakuName can only produce them from mcp_* instruments, and
// every label is a closed list, so a client cannot mint a series.
func TestMCPInstruments(t *testing.T) {
	ctx := t.Context()
	exp, err := NewExporter(BrokerBuildInfo, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(ctx) }()
	s, err := New(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	s.MCPCall(ctx, "human", "task", "ok", "claude-code", "legacy", 0.2)
	s.MCPCall(ctx, "run", "room_post", "tool_error", "maku", "modern", 16)
	s.MCPCall(ctx, "edge", "Drop Table", "exploded", "my-client", "2031", 1)
	s.MCPWait(ctx, "task", "settled")
	s.MCPWait(ctx, "poll", "gone")
	s.MCPQuestion(ctx, "form", "answered")
	s.MCPQuestion(ctx, "voice", "lost")
	body := scrape(t, exp.Handler())
	for _, want := range []string{
		`maku_mcp_calls_total{client="claude-code",generation="legacy",outcome="ok",server="human",tool="task"} 1`,
		`maku_mcp_calls_total{client="maku",generation="modern",outcome="tool_error",server="run",tool="room_post"} 1`,
		`maku_mcp_calls_total{client="other",generation="other",outcome="other",server="other",tool="other"} 1`,
		`maku_mcp_call_duration_seconds_bucket{outcome="ok",server="human",tool="task",le="0.25"} 1`,
		`maku_mcp_call_duration_seconds_bucket{outcome="tool_error",server="run",tool="room_post",le="15"} 0`,
		`maku_mcp_call_duration_seconds_bucket{outcome="tool_error",server="run",tool="room_post",le="25"} 1`,
		`maku_mcp_call_duration_seconds_count{outcome="ok",server="human",tool="task"} 1`,
		`maku_mcp_waits_total{mode="task",outcome="settled"} 1`,
		`maku_mcp_waits_total{mode="other",outcome="other"} 1`,
		`maku_mcp_questions_total{mode="form",outcome="answered"} 1`,
		`maku_mcp_questions_total{mode="other",outcome="other"} 1`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s", want)
		}
	}
	for _, leak := range []string{"Drop Table", "my-client", "exploded", "2031"} {
		if strings.Contains(body, leak) {
			t.Errorf("an unbounded value reached a label: %s", leak)
		}
	}
	for _, old := range []string{"\nmcp_calls_total", "\nmaku_rooms_mcp_calls_total"} {
		if strings.Contains(body, old) {
			t.Errorf("served under another name: %s", old)
		}
	}
}

func TestMakuNameCoversMCP(t *testing.T) {
	for in, want := range map[string]string{
		"mcp_calls_total":           "maku_mcp_calls_total",
		"mcp_call_duration_seconds": "maku_mcp_call_duration_seconds",
		"mcp":                       "",
		"mcpx_total":                "",
	} {
		if got := MakuName(in); got != want {
			t.Fatalf("MakuName(%q) = %q, want %q", in, got, want)
		}
	}
}
```

- [ ] **Step 2: Run them and see them fail.**

```bash
go test ./internal/metrics -run 'TestMCPInstruments|TestMakuNameCoversMCP' -race -count=1
```

Expected: build failure, `s.MCPCall undefined (type *Set has no field or method MCPCall)`.

- [ ] **Step 3: Implement.**

In `internal/metrics/metrics.go`, in `MakuName`, add a case after the `learning_` one (before `return ""`):

```go
	case strings.HasPrefix(name, "mcp_"):
		// Both MCP servers' family is mcp_*, served as maku_mcp_*: the series the direct-connection
		// design names, which a rooms_mcp_* instrument would have served as maku_rooms_mcp_*.
		return "maku_" + name
```

Update `MakuName`'s doc comment (`:68-71`): add "mcp_x becomes maku_mcp_x," after the `slack_x` clause.

In `Set` (`:215-217`), after the `knowledgeCalls metric.Int64Counter` field, add:

```go
	// mcpCalls, mcpCallSeconds, mcpWaits and mcpQuestions are both MCP servers' series, mcp_* in
	// Go and maku_mcp_* on scrape (mcp.go): unexported, since every label is a closed list.
	mcpCalls, mcpWaits, mcpQuestions metric.Int64Counter
	mcpCallSeconds                   metric.Float64Histogram
```

In `New`, right after the `rooms_knowledge_calls_total` block (`:382-384`), add:

```go
	check(s.registerMCP())
```

Create `internal/metrics/mcp.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package metrics

import (
	"context"
	"errors"
	"regexp"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// mcpCallBuckets sit on the bounds that end a call: :8090's 15 s, /mcp's 25 s under the web proxy
// and the 50 s of a bounded wait.
var mcpCallBuckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 15, 25, 50}

// The closed label lists of the mcp_* family; anything else reads "other".
var (
	mcpServers     = map[string]bool{"human": true, "run": true}
	mcpOutcomes    = map[string]bool{"ok": true, "tool_error": true, "refused": true, "protocol_error": true}
	mcpClients     = map[string]bool{"claude-code": true, "opencode": true, "codex": true, "gemini-cli": true, "cursor": true, "copilot": true, "maku": true, "other": true}
	mcpGenerations = map[string]bool{"legacy": true, "modern": true}
	mcpWaitModes   = map[string]bool{"task": true, "bounded": true}
	mcpWaitEnds    = map[string]bool{"settled": true, "needs_you": true, "timeout": true}
	mcpAskModes    = map[string]bool{"form": true, "text": true}
	mcpAskEnds     = map[string]bool{"answered": true, "abandoned": true}
	// mcpToolRE is a tool's name as either server spells its own; a caller passes the server's
	// name or "unknown", never the client's string, and this holds the label to that shape anyway.
	mcpToolRE = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
)

// registerMCP makes the four mcp_* instruments.
func (s *Set) registerMCP() error {
	var errs []error
	var err error
	s.mcpCalls, err = s.meter.Int64Counter("mcp_calls_total",
		metric.WithDescription("Tool calls on the MCP servers, by server, tool, outcome, client and protocol generation."))
	errs = append(errs, err)
	s.mcpCallSeconds, err = s.meter.Float64Histogram("mcp_call_duration_seconds",
		metric.WithDescription("One MCP tool call, from its decoded request to its answer."),
		metric.WithExplicitBucketBoundaries(mcpCallBuckets...))
	errs = append(errs, err)
	s.mcpWaits, err = s.meter.Int64Counter("mcp_waits_total",
		metric.WithDescription("Waits on a task over MCP, by mode and how they ended."))
	errs = append(errs, err)
	s.mcpQuestions, err = s.meter.Int64Counter("mcp_questions_total",
		metric.WithDescription("Planner questions put over MCP, by mode and outcome."))
	errs = append(errs, err)
	return errors.Join(errs...)
}

// MCPCall counts one tool call and records how long it took. server is human (/mcp) or run
// (:8090); tool the server's own name for it, or unknown; outcome ok, tool_error, refused or
// protocol_error; client one of the fixed client names; generation legacy or modern.
func (s *Set) MCPCall(ctx context.Context, server, tool, outcome, client, generation string, seconds float64) {
	if !mcpToolRE.MatchString(tool) {
		tool = "other"
	}
	server, outcome = closed(mcpServers, server), closed(mcpOutcomes, outcome)
	s.mcpCalls.Add(ctx, 1, metric.WithAttributes(attribute.String("server", server), attribute.String("tool", tool),
		attribute.String("outcome", outcome), attribute.String("client", closed(mcpClients, client)),
		attribute.String("generation", closed(mcpGenerations, generation))))
	s.mcpCallSeconds.Record(ctx, seconds, metric.WithAttributes(attribute.String("server", server),
		attribute.String("tool", tool), attribute.String("outcome", outcome)))
}

// MCPWait counts one wait: mode task (a native MCP task) or bounded, and outcome settled,
// needs_you or timeout.
func (s *Set) MCPWait(ctx context.Context, mode, outcome string) {
	s.mcpWaits.Add(ctx, 1, metric.WithAttributes(attribute.String("mode", closed(mcpWaitModes, mode)),
		attribute.String("outcome", closed(mcpWaitEnds, outcome))))
}

// MCPQuestion counts one planner question: mode form or text, and outcome answered or abandoned.
func (s *Set) MCPQuestion(ctx context.Context, mode, outcome string) {
	s.mcpQuestions.Add(ctx, 1, metric.WithAttributes(attribute.String("mode", closed(mcpAskModes, mode)),
		attribute.String("outcome", closed(mcpAskEnds, outcome))))
}
```

In `internal/metrics/metrics_test.go`, add one row to `TestMakuName`'s table (`:343-351`), after `slack_app_build_info`:

```go
		{"mcp_calls_total", "maku_mcp_calls_total"},
```

- [ ] **Step 4: Run and see them pass.**

```bash
go test ./internal/metrics -race -count=1
```

Expected: `ok  	github.com/Smana/maku/internal/metrics`. `TestNoopMeterWorks` (`metrics_test.go:218`) proves the instruments work on the no-op meter tests use.

- [ ] **Step 5: Commit.**

```bash
git add internal/metrics/mcp.go internal/metrics/mcp_test.go internal/metrics/metrics.go internal/metrics/metrics_test.go
git commit -m "feat(metrics): declare the maku_mcp_* family for both MCP servers"
```

---

## Task 3: `internal/mcpobs`, one request's span and count

**Files:**
- Create: `internal/mcpobs/mcpobs.go`
- Test: `internal/mcpobs/mcpobs_test.go`

**Interfaces:**
- Consumes: `mcpwire.Request`, `mcpwire.ReadMeta`, `mcpwire.Meta` (Task 1).
- Produces:
  - `const ServerHuman = "human"`, `ServerRun = "run"`; `const OutcomeOK = "ok"`, `OutcomeToolError = "tool_error"`, `OutcomeRefused = "refused"`, `OutcomeProtocolError = "protocol_error"`.
  - `type Recorder interface { MCPCall(ctx context.Context, server, tool, outcome, client, generation string, seconds float64) }` (`*metrics.Set` implements it, Task 2).
  - `type Observer struct { Server string; Tracer trace.Tracer; Calls Recorder; Now func() time.Time }`.
  - `func (o *Observer) Start(ctx context.Context, h http.Header, req mcpwire.Request) (context.Context, *Call)`; a nil `*Observer` returns `ctx, nil`.
  - `func From(ctx context.Context) *Call`; every `*Call` method is safe on nil.
  - `func (c *Call) Tool(name string)`, `func (c *Call) Room(id string)`, `func (c *Call) Settle(tool, outcome string)`, `func (c *Call) End(ctx context.Context)`.
  - `func Client(name string) string`.

- [ ] **Step 1: Write the failing tests.** Create `internal/mcpobs/mcpobs_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package mcpobs

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/Smana/maku/internal/mcpwire"
)

type counted struct {
	server, tool, outcome, client, generation string
	seconds                                   float64
}

type fakeRecorder struct{ calls []counted }

func (f *fakeRecorder) MCPCall(_ context.Context, server, tool, outcome, client, generation string, seconds float64) {
	f.calls = append(f.calls, counted{server, tool, outcome, client, generation, seconds})
}

// harness is an Observer over an in-memory span exporter, a fake recorder and a clock that
// advances two seconds per reading.
func harness(t *testing.T) (*Observer, *tracetest.InMemoryExporter, *fakeRecorder) {
	t.Helper()
	spans := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(spans))
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })
	rec := &fakeRecorder{}
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	return &Observer{Server: ServerHuman, Tracer: tp.Tracer("test"), Calls: rec,
		Now: func() time.Time { now = now.Add(2 * time.Second); return now }}, spans, rec
}

func request(method, params string) mcpwire.Request {
	return mcpwire.Request{JSONRPC: "2.0", ID: json.RawMessage(`1`), Method: method, Params: json.RawMessage(params)}
}

func attr(s tracetest.SpanStub, key string) string {
	for _, kv := range s.Attributes {
		if string(kv.Key) == key {
			return kv.Value.AsString()
		}
	}
	return ""
}

const (
	metaParent   = "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"
	headerParent = "00-11111111111111111111111111111111-2222222222222222-01"
)

func TestAToolCallIsOneSpanAndOneCount(t *testing.T) {
	o, spans, rec := harness(t)
	h := http.Header{"User-Agent": {"claude-code/2.1.0 (cli)"}, "Traceparent": {headerParent}}
	ctx, call := o.Start(t.Context(), h, request("tools/call", `{"name":"whatever the client typed","arguments":{"room":"3kq7x2ma"}}`))
	if From(ctx) != call || !trace.SpanContextFromContext(ctx).IsValid() {
		t.Fatal("the context carries neither the call nor its span")
	}
	call.Tool("room_tail")
	call.Room("3kq7x2ma")
	call.Settle("room_tail", OutcomeRefused)
	call.End(ctx)
	call.End(ctx) // a second End does nothing

	if len(rec.calls) != 1 || rec.calls[0] != (counted{"human", "room_tail", "refused", "claude-code", "legacy", 2}) {
		t.Fatalf("counted %+v", rec.calls)
	}
	got := spans.GetSpans()
	if len(got) != 1 {
		t.Fatalf("%d spans", len(got))
	}
	s := got[0]
	if s.Name != "mcp tools/call room_tail" || s.SpanKind != trace.SpanKindServer {
		t.Errorf("span %q kind %v", s.Name, s.SpanKind)
	}
	if s.SpanContext.TraceID().String() != "11111111111111111111111111111111" || s.Parent.SpanID().String() != "2222222222222222" {
		t.Errorf("not a child of the header's traceparent: %s %s", s.SpanContext.TraceID(), s.Parent.SpanID())
	}
	for key, want := range map[string]string{"mcp.method.name": "tools/call", "gen_ai.tool.name": "room_tail",
		"maku.mcp.server": "human", "maku.mcp.outcome": "refused", "maku.mcp.client": "claude-code",
		"maku.mcp.generation": "legacy", "agent.room_id": "3kq7x2ma"} {
		if attr(s, key) != want {
			t.Errorf("%s = %q, want %q", key, attr(s, key), want)
		}
	}
	if s.Status.Code == codes.Error {
		t.Error("a refusal is no span error")
	}
	if s.EndTime.Sub(s.StartTime) != 2*time.Second {
		t.Errorf("span lasted %s", s.EndTime.Sub(s.StartTime))
	}
}

func TestMetaTraceparentWinsOverTheHeader(t *testing.T) {
	o, spans, _ := harness(t)
	h := http.Header{"Traceparent": {headerParent}}
	ctx, call := o.Start(t.Context(), h, request("tools/list", `{"_meta":{"traceparent":"`+metaParent+`"}}`))
	call.End(ctx)
	if got := spans.GetSpans()[0].SpanContext.TraceID().String(); got != "0af7651916cd43dd8448eb211c80319c" {
		t.Fatalf("trace %s, want _meta's", got)
	}
	ctx, call = o.Start(t.Context(), h, request("tools/list", `{"_meta":{"traceparent":"00-00000000000000000000000000000000-0000000000000000-01"}}`))
	call.End(ctx)
	if got := spans.GetSpans()[1].SpanContext.TraceID().String(); got != "11111111111111111111111111111111" {
		t.Fatalf("an invalid _meta traceparent must fall back to the header's: %s", got)
	}
}

func TestOnlyToolCallsAreCounted(t *testing.T) {
	for name, c := range map[string]struct {
		method      string
		settle      [2]string // tool, outcome; empty: never settled
		want        []counted
		span        string
		spanIsError bool
	}{
		"a list is a span and no count":        {"tools/list", [2]string{}, nil, "mcp tools/list", false},
		"an unsettled call is a protocol error": {"tools/call", [2]string{}, []counted{{"human", "unknown", "protocol_error", "other", "legacy", 2}}, "mcp tools/call", true},
		"a failed task read counts under its tool": {"tasks/result", [2]string{"room_tail", OutcomeToolError},
			[]counted{{"human", "room_tail", "tool_error", "other", "legacy", 2}}, "mcp tasks/result room_tail", true},
		"a method the server does not know is other": {"x/secret ghp_abc", [2]string{}, nil, "mcp other", false},
	} {
		t.Run(name, func(t *testing.T) {
			o, spans, rec := harness(t)
			ctx, call := o.Start(t.Context(), http.Header{}, request(c.method, `{}`))
			if c.settle[0] != "" {
				call.Settle(c.settle[0], c.settle[1])
			}
			call.End(ctx)
			if len(rec.calls) != len(c.want) || (len(c.want) == 1 && rec.calls[0] != c.want[0]) {
				t.Errorf("counted %+v, want %+v", rec.calls, c.want)
			}
			s := spans.GetSpans()[0]
			if s.Name != c.span || (s.Status.Code == codes.Error) != c.spanIsError {
				t.Errorf("span %q status %v", s.Name, s.Status)
			}
		})
	}
}

func TestANilObserverAndANilCallDoNothing(t *testing.T) {
	var o *Observer
	ctx, call := o.Start(t.Context(), http.Header{}, request("tools/call", `{}`))
	call.Tool("task")
	call.Room("3kq7x2ma")
	call.Settle("task", OutcomeOK)
	call.End(ctx)
	if call != nil || From(ctx) != nil || From(t.Context()) != nil {
		t.Fatal("a nil observer made a call")
	}
	bare := &Observer{Server: ServerRun} // no tracer, no recorder, no clock
	ctx, call = bare.Start(t.Context(), http.Header{}, request("tools/call", `{}`))
	call.Settle("room_read", OutcomeOK)
	call.End(ctx)
}

func TestClient(t *testing.T) {
	for in, want := range map[string]string{
		"claude-code": "claude-code", "Claude Code": "claude-code", "claude-code/2.1.0": "claude-code",
		"opencode": "opencode", "OpenCode": "opencode",
		"codex": "codex", "codex-mcp-client": "codex", "codex_cli_rs": "codex",
		"gemini-cli": "gemini-cli", "gemini-cli-mcp-client": "gemini-cli",
		"cursor": "cursor", "cursor-vscode": "cursor",
		"github-copilot": "copilot", "Visual Studio Code": "copilot", "copilot": "copilot",
		"maku": "maku", "maku-mcp": "maku", "agent-run": "maku",
		"": "other", "curl": "other", "Go-http-client": "other", "claude": "other", `x",tool="y`: "other",
	} {
		if got := Client(in); got != want {
			t.Errorf("Client(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTheClientIsReadInOrder(t *testing.T) {
	o, _, rec := harness(t)
	for name, c := range map[string]struct {
		ua, method, params, want string
	}{
		"_meta first":             {"cursor/1", "tools/call", `{"_meta":{"io.modelcontextprotocol/clientInfo":{"name":"opencode"}}}`, "opencode"},
		"then initialize's":       {"cursor/1", "initialize", `{"clientInfo":{"name":"codex-mcp-client"}}`, "codex"},
		"then the User-Agent":     {"claude-code/2.1.0 (cli)", "tools/call", `{}`, "claude-code"},
		"and nothing known is other": {"", "tools/call", `{}`, "other"},
	} {
		t.Run(name, func(t *testing.T) {
			rec.calls = nil
			ctx, call := o.Start(t.Context(), http.Header{"User-Agent": {c.ua}}, request(c.method, c.params))
			call.Settle("task", OutcomeOK)
			call.End(ctx)
			if len(rec.calls) != 1 || rec.calls[0].client != c.want {
				t.Fatalf("counted %+v, want client %s", rec.calls, c.want)
			}
		})
	}
}
```

- [ ] **Step 2: Run them and see them fail.**

```bash
go test ./internal/mcpobs -race -count=1
```

Expected: build failure, `undefined: Observer`, `undefined: From`, `undefined: Client`.

- [ ] **Step 3: Implement.** Create `internal/mcpobs/mcpobs.go`:

```go
// SPDX-License-Identifier: Apache-2.0

// Package mcpobs observes one MCP request on either of the broker's servers, the humans' /mcp and
// the runs' :8090: a server span named "mcp <method> <tool>" that continues the caller's W3C trace
// context (from _meta first, the HTTP header second), and, for a tool call, one count and one
// duration. It answers nothing and refuses nothing. A span and a label carry the server's own
// names and closed lists only: a method, a tool or a client string the caller sent is mapped
// first, and no argument, result, header value or error text is ever recorded.
package mcpobs

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"github.com/Smana/maku/internal/mcpwire"
)

// The server label's two values.
const (
	ServerHuman = "human" // POST /mcp on :8080
	ServerRun   = "run"   // :8090
)

// The outcome of a tool call.
const (
	OutcomeOK            = "ok"             // a result
	OutcomeToolError     = "tool_error"     // the call ran and failed
	OutcomeRefused       = "refused"        // the tool or the server refused it, in words the model reads
	OutcomeProtocolError = "protocol_error" // the answer was a JSON-RPC error
)

// toolCall is the one method that is always counted; unknownTool is its tool when none resolved.
const (
	toolCall    = "tools/call"
	unknownTool = "unknown"
	other       = "other"
)

// methods are the method names a span may carry; any other reads "other".
var methods = []string{"initialize", "ping", "server/discover", "tools/list", toolCall, "prompts/list", "prompts/get",
	"tasks/get", "tasks/result", "tasks/update", "tasks/cancel", "resources/read", "skills/list", "skills/get"}

// Recorder counts one tool call; *metrics.Set implements it.
type Recorder interface {
	MCPCall(ctx context.Context, server, tool, outcome, client, generation string, seconds float64)
}

// Observer observes one server's requests. Tracer nil starts no span, Calls nil counts nothing,
// Now nil reads the wall clock. A nil *Observer observes nothing.
type Observer struct {
	Server string
	Tracer trace.Tracer
	Calls  Recorder
	Now    func() time.Time
}

func (o *Observer) now() time.Time {
	if o.Now != nil {
		return o.Now()
	}
	return time.Now()
}

// Call is one observed request, owned by the goroutine that serves it: not for concurrent use.
// Every method is safe on a nil *Call.
type Call struct {
	o                          *Observer
	span                       trace.Span
	start                      time.Time
	method, client, generation string
	tool, outcome, room        string
	ended                      bool
}

type callKey struct{}

// From is the call Start put in ctx, or nil.
func From(ctx context.Context) *Call {
	c, _ := ctx.Value(callKey{}).(*Call)
	return c
}

// Start opens req's span and returns the context that carries it and its Call. h is the request's
// headers: the fallback trace context and client name are read from them, and nothing else.
func (o *Observer) Start(ctx context.Context, h http.Header, req mcpwire.Request) (context.Context, *Call) {
	if o == nil {
		return ctx, nil
	}
	meta := mcpwire.ReadMeta(req)
	c := &Call{o: o, start: o.now(), method: other, client: Client(clientName(meta, h)), generation: string(meta.Generation())}
	if slices.Contains(methods, req.Method) {
		c.method = req.Method
	}
	if o.Tracer != nil {
		ctx, c.span = o.Tracer.Start(remote(ctx, meta, h), "mcp "+c.method, trace.WithSpanKind(trace.SpanKindServer),
			trace.WithTimestamp(c.start), trace.WithAttributes(attribute.String("mcp.method.name", c.method),
				attribute.String("maku.mcp.server", o.Server), attribute.String("maku.mcp.client", c.client),
				attribute.String("maku.mcp.generation", c.generation)))
	}
	return context.WithValue(ctx, callKey{}, c), c
}

// remote is ctx with the caller's span context: _meta's traceparent when it is a valid one, else
// the Traceparent header's.
func remote(ctx context.Context, meta mcpwire.Meta, h http.Header) context.Context {
	var tc propagation.TraceContext
	if meta.Traceparent != "" {
		in := tc.Extract(ctx, propagation.MapCarrier{"traceparent": meta.Traceparent, "tracestate": meta.Tracestate})
		if trace.SpanContextFromContext(in).IsValid() {
			return in
		}
	}
	return tc.Extract(ctx, propagation.HeaderCarrier(h))
}

// clientName is what the request calls its client: clientInfo's name, else User-Agent's product.
func clientName(meta mcpwire.Meta, h http.Header) string {
	if meta.ClientName != "" {
		return meta.ClientName
	}
	product, _, _ := strings.Cut(h.Get("User-Agent"), "/")
	return product
}

// clients maps a normalised name's prefix to the fixed client names, first match first.
var clients = []struct{ prefix, client string }{
	{"claude-code", "claude-code"}, {"opencode", "opencode"}, {"codex", "codex"}, {"gemini-cli", "gemini-cli"},
	{"cursor", "cursor"}, {"github-copilot", "copilot"}, {"copilot", "copilot"}, {"visual-studio-code", "copilot"},
	{"vscode", "copilot"}, {"maku", "maku"}, {"agent-run", "maku"},
}

// Client maps a client's own name (clientInfo.name, or a User-Agent product) to one of
// claude-code, opencode, codex, gemini-cli, cursor, copilot, maku or other, so that a client
// cannot mint a label value.
func Client(name string) string {
	n := strings.NewReplacer(" ", "-", "_", "-").Replace(strings.ToLower(strings.TrimSpace(name)))
	for _, c := range clients {
		if strings.HasPrefix(n, c.prefix) {
			return c.client
		}
	}
	return other
}

// Tool names the tool the call resolved to: the server's own name for it, never the caller's.
func (c *Call) Tool(name string) {
	if c == nil || name == "" {
		return
	}
	c.tool = name
	if c.span != nil {
		c.span.SetName("mcp " + c.method + " " + name)
	}
}

// Room names the room the call is about, by its id.
func (c *Call) Room(id string) {
	if c != nil {
		c.room = id
	}
}

// Settle records how the tool call ended: one of the Outcome constants, under tool.
func (c *Call) Settle(tool, outcome string) {
	if c == nil {
		return
	}
	c.Tool(tool)
	c.outcome = outcome
}

// End closes the span and counts the call once: a tools/call always, and any other request that
// was settled (a task read that failed). An unsettled tools/call was answered with a JSON-RPC
// error. ctx is the request's, for the count alone.
func (c *Call) End(ctx context.Context) {
	if c == nil || c.ended {
		return
	}
	c.ended = true
	counted := c.method == toolCall || c.outcome != ""
	outcome, tool := c.outcome, c.tool
	if counted && outcome == "" {
		outcome = OutcomeProtocolError
	}
	if counted && tool == "" {
		tool = unknownTool
	}
	end := c.o.now()
	if c.span != nil {
		if tool != "" {
			c.span.SetAttributes(attribute.String("gen_ai.tool.name", tool))
		}
		if outcome != "" {
			c.span.SetAttributes(attribute.String("maku.mcp.outcome", outcome))
		}
		if c.room != "" {
			c.span.SetAttributes(attribute.String("agent.room_id", c.room))
		}
		if outcome == OutcomeToolError || outcome == OutcomeProtocolError {
			c.span.SetStatus(codes.Error, outcome) // the code only: an error's text can echo a value
		}
		c.span.End(trace.WithTimestamp(end))
	}
	if counted && c.o.Calls != nil {
		c.o.Calls.MCPCall(ctx, c.o.Server, tool, outcome, c.client, c.generation, end.Sub(c.start).Seconds())
	}
}
```

- [ ] **Step 4: Run and see them pass.**

```bash
go test ./internal/mcpobs -race -count=1
```

Expected: `ok  	github.com/Smana/maku/internal/mcpobs`.

- [ ] **Step 5: Commit.**

```bash
git add internal/mcpobs
git commit -m "feat(mcpobs): one span and one count per MCP tool call"
```

---

## Task 4: instrument the humans' `/mcp`

**Files:**
- Modify: `internal/humanapi/server.go:184-185` (after the `MCP bool` field)
- Modify: `internal/humanapi/mcp.go:5-20` (imports), `:205-208` (`mcp`, after the notification branch), `:300-302` (`mcpCall`, after the tool is resolved), `:373-377` (`mcpCounted`)
- Modify: `internal/humanapi/ws_test.go:334-336` (`setup`'s `Server` literal)
- Test: `internal/humanapi/mcpobs_test.go` (create)

**Interfaces:**
- Consumes: `mcpobs.Observer`, `mcpobs.From`, `(*mcpobs.Call).Tool/Room/Settle/End`, the `Outcome*` constants (Task 3); `(*metrics.Set).MCPCall` (Task 2); the test helpers `setup`, `mcpOn`, `viaRoomctl`, `rpc`, `call`, `scrape` (`ws_test.go:309,471`, `mcp_test.go:19-64`, `mcpread_test.go:25`).
- Produces: `humanapi.Server.MCPObserver *mcpobs.Observer`. The legacy counter's three outcomes map to the new ones by `mcpOutcome`: `ok` → `ok`, `refused` → `refused`, `error` → `tool_error`.

- [ ] **Step 1: Write the failing test.** Create `internal/humanapi/mcpobs_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"strings"
	"testing"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/Smana/maku/internal/fanout"
)

// Slice 1 of the direct connection: /mcp counts each tool call on maku_mcp_calls_total and its
// histogram, keeps the older counter, and gives every request a span.
func TestMCPCallsAreCountedAndTraced(t *testing.T) {
	spans := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(spans))
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })
	e := setup(t, mcpOn, func(s *Server, _ *fanout.Hub, _ *hubView) { s.MCPObserver.Tracer = tp.Tracer("test") })
	h := viaRoomctl("dev", "User-Agent", "claude-code/2.1.0", "Traceparent", "00-11111111111111111111111111111111-2222222222222222-01")

	if got := call(t, e, h, "rooms_list", map[string]any{}); got.isError {
		t.Fatalf("rooms_list: %s", got.text)
	}
	if got := call(t, e, h, "rooms_list", map[string]any{"repo": "not a repo"}); !got.isError {
		t.Fatal("a bad repo must be refused")
	}
	if _, out := rpc(t, e, h, "tools/call", map[string]any{"name": "ghp_not_a_tool"}); rpcCode(out) != -32602 {
		t.Fatalf("an unknown tool: %v", out)
	}
	rpc(t, e, h, "tools/list", map[string]any{"_meta": map[string]any{"traceparent": "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"}})

	body := scrape(t, e)
	for _, want := range []string{
		`maku_mcp_calls_total{client="claude-code",generation="legacy",outcome="ok",server="human",tool="rooms_list"} 1`,
		`maku_mcp_calls_total{client="claude-code",generation="legacy",outcome="refused",server="human",tool="rooms_list"} 1`,
		`maku_mcp_calls_total{client="claude-code",generation="legacy",outcome="protocol_error",server="human",tool="unknown"} 1`,
		`maku_mcp_call_duration_seconds_count{outcome="ok",server="human",tool="rooms_list"} 1`,
		// The older counter is still emitted, with its own outcomes.
		`maku_rooms_human_mcp_calls_total{outcome="ok",tool="rooms_list"} 1`,
		`maku_rooms_human_mcp_calls_total{outcome="refused",tool="rooms_list"} 1`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(body, "ghp_not_a_tool") {
		t.Error("the client's tool name reached a label")
	}

	names := map[string]string{} // span name -> trace id
	for _, s := range spans.GetSpans() {
		names[s.Name] = s.SpanContext.TraceID().String()
		if strings.Contains(s.Name, "ghp_not_a_tool") {
			t.Errorf("the client's tool name reached a span: %s", s.Name)
		}
	}
	if names["mcp tools/call rooms_list"] != "11111111111111111111111111111111" {
		t.Errorf("the tool call does not continue the header's trace: %v", names)
	}
	if names["mcp tools/list"] != "0af7651916cd43dd8448eb211c80319c" {
		t.Errorf("the list does not continue _meta's trace: %v", names)
	}
	if _, ok := names["mcp tools/call"]; !ok {
		t.Errorf("the unknown tool's call has no span: %v", names)
	}
}

// A server with no observer serves /mcp as before.
func TestMCPWithoutAnObserver(t *testing.T) {
	e := setup(t, mcpOn, func(s *Server, _ *fanout.Hub, _ *hubView) { s.MCPObserver = nil })
	if got := call(t, e, viaRoomctl("dev"), "rooms_list", map[string]any{}); got.isError {
		t.Fatalf("rooms_list: %s", got.text)
	}
	if strings.Contains(scrape(t, e), "maku_mcp_calls_total{") {
		t.Fatal("counted without an observer")
	}
}
```

- [ ] **Step 2: Run it and see it fail.**

```bash
go test ./internal/humanapi -run 'TestMCPCallsAreCountedAndTraced|TestMCPWithoutAnObserver' -race -count=1
```

Expected: build failure, `s.MCPObserver undefined (type *Server has no field or method MCPObserver)`.

- [ ] **Step 3: Implement.**

In `internal/humanapi/server.go`, after the `MCP bool` field (`:184-185`), add (and import `"github.com/Smana/maku/internal/mcpobs"`):

```go
	// MCPObserver gives each /mcp request its span and each tool call its count on the mcp_*
	// series; nil observes nothing. The older rooms_human_mcp_calls_total is counted either way.
	MCPObserver *mcpobs.Observer
```

In `internal/humanapi/mcp.go`, add `"regexp"` and `"github.com/Smana/maku/internal/mcpobs"` to the imports.

In `mcp`, right after the notification branch (`:205-208`) and before the rate limit, add:

```go
	// From here every answer is one observed request: a span, and for a tool call a count.
	ctx, obs := s.MCPObserver.Start(r.Context(), r.Header, req)
	defer obs.End(ctx)
	r = r.WithContext(ctx)
```

In `mcpCall`, right after the `switch` that resolves `t` (`:288-300`) and before `ctx, cancel := mcpContext(r)`, add:

```go
	obs := mcpobs.From(r.Context())
	obs.Tool(t.name)
	obs.Room(roomArg(c.Arguments))
```

Replace `mcpCounted` (`:373-377`) with:

```go
func (s *Server) mcpCounted(ctx context.Context, tool, outcome string) {
	if s.Metrics != nil {
		s.Metrics.MCPCalls.Add(ctx, 1, metric.WithAttributes(attribute.String("tool", tool), attribute.String("outcome", outcome)))
	}
	mcpobs.From(ctx).Settle(tool, mcpOutcome(outcome))
}

// mcpOutcome is the mcp_* series' outcome for the older counter's: its error is a tool's failure.
func mcpOutcome(counted string) string {
	if counted == "error" {
		return mcpobs.OutcomeToolError
	}
	return counted
}

// roomIDRE is a room id (envelope's eight base32 characters), as the room tools' schemas spell it.
var roomIDRE = regexp.MustCompile(`^[a-z2-7]{8}$`)

// roomArg is the room a tool's arguments name, for the span: an id of the right shape, or "".
func roomArg(args json.RawMessage) string {
	var a struct {
		Room string `json:"room"`
	}
	if json.Unmarshal(args, &a) != nil || !roomIDRE.MatchString(a.Room) {
		return ""
	}
	return a.Room
}
```

In `internal/humanapi/ws_test.go`, in `setup` (`:334-336`), add the observer to the `Server` literal (and import `"github.com/Smana/maku/internal/mcpobs"`):

```go
	srv := &Server{Humans: headerAuth{}, Groups: groups, WebClient: func() string { return "web" },
		Rooms: fake.NewClientBuilder().WithScheme(s).WithObjects(room, elsewhere).Build(), Namespace: namespace,
		Log: log, Hub: subs, Runs: runs, Metrics: m,
		MCPObserver: &mcpobs.Observer{Server: mcpobs.ServerHuman, Calls: m}}
```

- [ ] **Step 4: Run and see them pass, with the neighbours.**

```bash
go test ./internal/humanapi -run 'MCP|Tasks|Relay|Sponsored|Prompts' -race -count=1
```

Expected: `ok  	github.com/Smana/maku/internal/humanapi`. The existing tests that read `rooms_human_mcp_calls_total` still pass: the older counter is untouched.

- [ ] **Step 5: Commit.**

```bash
git add internal/humanapi/server.go internal/humanapi/mcp.go internal/humanapi/mcpobs_test.go internal/humanapi/ws_test.go
git commit -m "feat(humanapi): count and trace /mcp tool calls on the maku_mcp_* series"
```

---

## Task 5: instrument the runs' `:8090`

**Files:**
- Modify: `internal/mcp/server.go:15-38` (imports), `:114-128` (`Server`), `:316-320` and `:347-348` (`ServeHTTP`), `:363-399` (`call`)
- Test: `internal/mcp/observe_test.go` (create)

**Interfaces:**
- Consumes: `mcpobs.Observer`, `mcpobs.From`, `Outcome*` (Task 3); the test helpers `testServer`, `watcher`, `newClock`, `rpc`, `sub` (`internal/mcp/server_test.go:29-127`).
- Produces: `mcp.Server.Observer *mcpobs.Observer`. What `:8090` answers is byte for byte what it answered before.

- [ ] **Step 1: Write the failing test.** Create `internal/mcp/observe_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"testing"
	"time"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/Smana/maku/internal/mcpobs"
)

type toolCount struct{ server, tool, outcome, client, generation string }

type fakeCalls struct{ got []toolCount }

func (f *fakeCalls) MCPCall(_ context.Context, server, tool, outcome, client, generation string, _ float64) {
	f.got = append(f.got, toolCount{server, tool, outcome, client, generation})
}

// Slice 1 of the direct connection: a run's tool call on :8090 is counted by tool and outcome and
// carries a span with its room; lists and initialize are spans only.
func TestRunToolCallsAreCountedAndTraced(t *testing.T) {
	spans := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(spans))
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })
	c := newClock()
	s, _ := testServer(watcher(t, "reviewer"), c)
	calls := &fakeCalls{}
	s.Observer = &mcpobs.Observer{Server: mcpobs.ServerRun, Tracer: tp.Tracer("test"), Calls: calls}

	args := map[string]any{"arguments": map[string]any{}}
	named := func(name string) map[string]any { return map[string]any{"name": name, "arguments": args["arguments"]} }
	for _, req := range []struct {
		method string
		params any
	}{
		{"initialize", map[string]any{"protocolVersion": "2025-11-25", "clientInfo": map[string]any{"name": "agent-run", "version": "1"}}},
		{"tools/list", nil},
		{"tools/call", named("room_read")},     // ok
		{"tools/call", named("room_sealed")},   // the tool failed
		{"tools/call", named("room_badargs")},  // the tool refused its arguments: still the tool's failure
		{"tools/call", named("room_judge")},    // not the reviewer's: refused
		{"tools/call", named("ghp_not_a_tool")}, // unknown: refused, tool unknown
		{"tools/call", map[string]any{}},       // no name: a JSON-RPC error
	} {
		c.add(time.Second)
		rpc(t, s, "k", sub, req.method, req.params)
	}

	want := []toolCount{
		{"run", "room_read", "ok", "other", "legacy"},
		{"run", "room_sealed", "tool_error", "other", "legacy"},
		{"run", "room_badargs", "tool_error", "other", "legacy"},
		{"run", "room_judge", "refused", "other", "legacy"},
		{"run", "unknown", "refused", "other", "legacy"},
		{"run", "unknown", "protocol_error", "other", "legacy"},
	}
	if len(calls.got) != len(want) {
		t.Fatalf("counted %+v", calls.got)
	}
	for i := range want {
		if calls.got[i] != want[i] {
			t.Errorf("call %d = %+v, want %+v", i, calls.got[i], want[i])
		}
	}

	got := spans.GetSpans()
	if len(got) != 8 {
		t.Fatalf("%d spans, want one per answered request", len(got))
	}
	if got[0].Name != "mcp initialize" || got[1].Name != "mcp tools/list" || got[2].Name != "mcp tools/call room_read" {
		t.Errorf("span names %q %q %q", got[0].Name, got[1].Name, got[2].Name)
	}
	room, client := "", ""
	for _, kv := range got[2].Attributes {
		switch string(kv.Key) {
		case "agent.room_id":
			room = kv.Value.AsString()
		}
	}
	for _, kv := range got[0].Attributes {
		if string(kv.Key) == "maku.mcp.client" {
			client = kv.Value.AsString()
		}
	}
	if room != "3kq7x2ma" || client != "maku" {
		t.Errorf("room %q client %q, want the run's room and the harness as maku", room, client)
	}
}

// A refusal before the message is read (no key, a dead run, the rate limit) is neither a span nor
// a count: it stays on rooms_rejected_actions_total.
func TestARefusedRequestIsNotObserved(t *testing.T) {
	spans := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(spans))
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })
	s, _ := testServer(watcher(t, "reviewer"), newClock())
	calls := &fakeCalls{}
	s.Observer = &mcpobs.Observer{Server: mcpobs.ServerRun, Tracer: tp.Tracer("test"), Calls: calls}
	if out := rpc(t, s, "wrong", sub, "tools/call", map[string]any{"name": "room_read"}); out.status != 401 {
		t.Fatalf("a wrong key: %d", out.status)
	}
	if len(calls.got) != 0 || len(spans.GetSpans()) != 0 {
		t.Fatalf("observed a refused request: %+v, %d spans", calls.got, len(spans.GetSpans()))
	}
}
```

- [ ] **Step 2: Run it and see it fail.**

```bash
go test ./internal/mcp -run 'TestRunToolCallsAreCountedAndTraced|TestARefusedRequestIsNotObserved' -race -count=1
```

Expected: build failure, `s.Observer undefined (type *Server has no field or method Observer)`.

- [ ] **Step 3: Implement.** In `internal/mcp/server.go`:

Add `"github.com/Smana/maku/internal/mcpobs"` to the imports.

In `Server` (`:114-128`), after `OnReject`, add:

```go
	// Observer gives each answered request its span and each tool call its count on the mcp_*
	// series; nil observes nothing. It changes nothing :8090 answers.
	Observer *mcpobs.Observer
```

In `ServeHTTP`, right after the notification branch (`:316-319`) and before `switch req.Method`, add:

```go
	ctx, obs := s.Observer.Start(r.Context(), r.Header, req)
	defer obs.End(ctx)
	obs.Room(run.Room)
```

and change the `tools/call` case (`:347-348`) to pass that context:

```go
	case "tools/call":
		s.call(ctx, w, req, run, harness)
```

Replace `call` (`:363-399`) with (the answers are unchanged; four `Settle` lines are new):

```go
func (s *Server) call(ctx context.Context, w http.ResponseWriter, req mcpwire.Request, run runwatch.Run, harness bool) {
	var p struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if len(req.Params) == 0 || json.Unmarshal(req.Params, &p) != nil || p.Name == "" {
		mcpwire.Write(w, req.ID, nil, &mcpwire.Error{Code: mcpwire.InvalidParams, Message: "tools/call takes {name, arguments}"})
		return
	}
	obs := mcpobs.From(ctx)
	// An unknown tool and one the role lacks answer alike.
	i := slices.IndexFunc(s.Tools, func(t Tool) bool { return t.Name == p.Name })
	agent := policy.Subject{Kind: envelope.ActorAgent, ID: "agent:" + run.ID}
	if i < 0 || !s.Tools[i].servedTo(run, harness) || !policy.Allowed(agent, s.Tools[i].Action) {
		s.reject(ctx, "tool_not_permitted")
		known := "" // the series names a tool the server has, never the caller's string
		if i >= 0 {
			known = s.Tools[i].Name
			if s.Tools[i].OnRefused != nil {
				s.Tools[i].OnRefused(ctx)
			}
		}
		obs.Settle(known, mcpobs.OutcomeRefused)
		mcpwire.Write(w, req.ID, mcpwire.ToolError("not_permitted: this tool is not one of the "+run.Role+" role's"), nil)
		return
	}
	t := s.Tools[i]
	obs.Tool(t.Name)
	out, err := t.Call(ctx, Caller{Run: run}, p.Arguments)
	if err != nil {
		obs.Settle(t.Name, mcpobs.OutcomeToolError)
		mcpwire.Write(w, req.ID, mcpwire.ToolError(s.failure(ctx, t.Name, run, err)), nil)
		return
	}
	if c, ok := out.(mcpwire.Content); ok { // a result the tool built: an image part (room_image)
		obs.Settle(t.Name, mcpobs.OutcomeOK)
		mcpwire.Write(w, req.ID, c, nil)
		return
	}
	res, err := mcpwire.ToolResult(out)
	if err != nil {
		obs.Settle(t.Name, mcpobs.OutcomeToolError)
		mcpwire.Write(w, req.ID, mcpwire.ToolError(s.failure(ctx, t.Name, run, err)), nil)
		return
	}
	obs.Settle(t.Name, mcpobs.OutcomeOK)
	mcpwire.Write(w, req.ID, res, nil)
}
```

`(*mcpobs.Call).Settle` with an empty tool leaves the tool unset, and `End` then reads it as `unknown` (Task 3), which is what the unknown-tool row of the test expects.

- [ ] **Step 4: Run and see them pass, with the whole package.**

```bash
go test ./internal/mcp -race -count=1
```

Expected: `ok  	github.com/Smana/maku/internal/mcp`. Every existing test passes unchanged: nothing `:8090` answers moved.

- [ ] **Step 5: Commit.**

```bash
git add internal/mcp/server.go internal/mcp/observe_test.go
git commit -m "feat(mcp): count and trace the runs' tool calls on :8090"
```

---

## Task 6: the broker's tracer provider and its config key

**Files:**
- Modify: `internal/config/config.go:953-955` (`Config`, after `Learning`), `:1204` (`Validate`)
- Modify: `internal/config/config_test.go` (append `TestTracing`)
- Create: `internal/app/tracing.go`, `internal/app/tracing_test.go`
- Modify: `internal/app/broker.go:298-302` (after the metric set), `:371-373` (after `humans.Sponsored`), `:422-427` (the room tools server)

**Interfaces:**
- Consumes: `config.Load`, the test's `valid` document and `write(t, body)` (`internal/config/config_test.go:17,39`); `traceDrain` (`internal/app/factory.go:91`, same package); `mcpobs.Observer`, `mcpobs.ServerHuman`, `mcpobs.ServerRun`; `humanapi.Server.MCPObserver` (Task 4); `mcp.Server.Observer` (Task 5); `roomToolsServer` returns `*mcp.Server` (`internal/app/mcp.go:83`).
- Produces: `config.TracingConfig{OTLPEndpoint string}` at `Config.Tracing` (`tracing.otlpEndpoint`); `func brokerTracing(ctx context.Context, endpoint string) (trace.TracerProvider, func(context.Context), error)`; `func mcpObserver(server string, tp trace.TracerProvider, m *metrics.Set) *mcpobs.Observer`.

- [ ] **Step 1: Write the failing tests.**

Append to `internal/config/config_test.go`:

```go
func TestTracing(t *testing.T) {
	c, err := Load(write(t, valid))
	if err != nil || c.Tracing.OTLPEndpoint != "" {
		t.Fatalf("unset: endpoint %q, err %v", c.Tracing.OTLPEndpoint, err)
	}
	c, err = Load(write(t, valid+"\ntracing:\n  otlpEndpoint: collector.observability.svc.cluster.local:4317\n"))
	if err != nil || c.Tracing.OTLPEndpoint != "collector.observability.svc.cluster.local:4317" {
		t.Fatalf("set: endpoint %q, err %v", c.Tracing.OTLPEndpoint, err)
	}
	for name, endpoint := range map[string]string{
		"a URL is not host:port": "http://collector.observability.svc:4318",
		"a host with no port":    "collector.observability.svc",
		"a path":                 "collector:4317/v1/traces",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load(write(t, valid+"\ntracing:\n  otlpEndpoint: \""+endpoint+"\"\n"))
			if err == nil || !strings.Contains(err.Error(), "tracing.otlpEndpoint") {
				t.Fatalf("err %v, want tracing.otlpEndpoint refused", err)
			}
		})
	}
	if _, err := Load(write(t, valid+"\ntracing:\n  endpoint: collector:4317\n")); err == nil {
		t.Fatal("an unknown tracing key must fail the strict decode")
	}
}
```

(`valid` at `config_test.go:17` ends with a top-level key, so a top-level `tracing:` appended after it is well-formed. If `strings` is not yet imported in that file, add it.)

Create `internal/app/tracing_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"testing"
	"time"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/Smana/maku/internal/mcpobs"
	"github.com/Smana/maku/internal/metrics"
)

func TestBrokerTracing(t *testing.T) {
	t.Run("off without an endpoint", func(t *testing.T) {
		tp, stop, err := brokerTracing(t.Context(), "")
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := tp.(noop.TracerProvider); !ok {
			t.Fatalf("provider %T, want the no-op one", tp)
		}
		stop(t.Context())
	})
	t.Run("an endpoint builds a provider that dials lazily and stops in time", func(t *testing.T) {
		// Nothing listens there: the exporter dials on the first export, so the start succeeds.
		tp, stop, err := brokerTracing(t.Context(), "127.0.0.1:1")
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := tp.(*sdktrace.TracerProvider); !ok {
			t.Fatalf("provider %T, want the SDK's", tp)
		}
		_, span := tp.Tracer("test").Start(t.Context(), "mcp tools/list")
		span.End()
		done := make(chan struct{})
		go func() { stop(context.Background()); close(done) }()
		select {
		case <-done:
		case <-time.After(traceDrain + 5*time.Second):
			t.Fatal("stop never returned: an unreachable collector must not hold the drain")
		}
	})
}

func TestMCPObserver(t *testing.T) {
	m, err := metrics.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	o := mcpObserver(mcpobs.ServerRun, noop.NewTracerProvider(), m)
	if o.Server != "run" || o.Tracer == nil || o.Calls == nil || o.Now == nil {
		t.Fatalf("observer %+v", o)
	}
}
```

- [ ] **Step 2: Run them and see them fail.**

```bash
go test ./internal/config -run TestTracing -race -count=1
go test ./internal/app -run 'TestBrokerTracing|TestMCPObserver' -race -count=1
```

Expected: the first fails at build with `c.Tracing undefined (type Config has no field or method Tracing)`; the second with `undefined: brokerTracing` and `undefined: mcpObserver`.

- [ ] **Step 3: Implement.**

In `internal/config/config.go`, in `Config` after the `Learning` field (`:953-954`), add:

```go
	// Tracing is where the broker's spans go: the MCP servers', on POST /mcp and :8090.
	Tracing TracingConfig `json:"tracing,omitzero"`
```

and, after `LessonsConfig` (`:957-960`):

```go
// TracingConfig is the broker's span export (tracing.otlpEndpoint): the trace collector's
// OTLP/gRPC port as host:port, in the cluster, plaintext, as the factory's. Empty: no span leaves.
type TracingConfig struct {
	OTLPEndpoint string `json:"otlpEndpoint,omitempty"`
}

// otlpEndpointRE is host:port, the form the factory's tracing.otlpEndpoint takes.
var otlpEndpointRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?:[0-9]{1,5}$`)
```

In `Validate` (`:1204`), right after `var errs []error`, add:

```go
	if e := c.Tracing.OTLPEndpoint; e != "" && !otlpEndpointRE.MatchString(e) {
		errs = append(errs, fmt.Errorf("tracing.otlpEndpoint %q is not host:port", e))
	}
```

Create `internal/app/tracing.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"fmt"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/Smana/maku/internal/mcpobs"
	"github.com/Smana/maku/internal/metrics"
	"github.com/Smana/maku/internal/version"
)

// brokerTraceExport bounds one batch's export: a collector that never answers costs a batch, not
// the exporter's queue.
const brokerTraceExport = 5 * time.Second

// brokerTracing is the broker's tracer provider: the MCP servers' spans, batched over OTLP/gRPC to
// endpoint (host:port), plaintext, as the factory's (the collector's platform port is in-cluster).
// An empty endpoint is the no-op provider: spans cost nothing and nothing leaves. The exporter
// dials lazily, so an unreachable collector loses spans, never the broker's start. The returned
// stop flushes within traceDrain.
func brokerTracing(ctx context.Context, endpoint string) (trace.TracerProvider, func(context.Context), error) {
	if endpoint == "" {
		return noop.NewTracerProvider(), func(context.Context) {}, nil
	}
	exp, err := otlptracegrpc.New(ctx, otlptracegrpc.WithEndpoint(endpoint), otlptracegrpc.WithInsecure())
	if err != nil {
		return nil, nil, fmt.Errorf("otlp trace exporter: %w", err)
	}
	tp := sdktrace.NewTracerProvider(sdktrace.WithBatcher(exp, sdktrace.WithExportTimeout(brokerTraceExport)),
		sdktrace.WithResource(resource.NewSchemaless(attribute.String("service.name", "maku-broker"),
			attribute.String("service.version", version.Version))))
	return tp, func(ctx context.Context) {
		dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), traceDrain)
		defer cancel()
		_ = tp.Shutdown(dctx) // flushes, then closes the exporter
	}, nil
}

// mcpObserver is server's observer over the broker's tracer provider and metric set: human for
// POST /mcp, run for :8090.
func mcpObserver(server string, tp trace.TracerProvider, m *metrics.Set) *mcpobs.Observer {
	return &mcpobs.Observer{Server: server, Tracer: tp.Tracer("github.com/Smana/maku/internal/mcpobs"), Calls: m, Now: time.Now}
}
```

In `internal/app/broker.go`:

After the metric set is built (`:299-302`, the `m, err := metrics.New(exp.Meter())` block), add:

```go
	tp, stopTracing, err := brokerTracing(ctx, cfg.Tracing.OTLPEndpoint)
	if err != nil {
		return fmt.Errorf("room-broker: %w", err)
	}
	defer stopTracing(ctx) // before the metrics provider: the last calls' counts are still scraped
```

After `humans.Sponsored = a.sponsored`'s block (`:371-373`), add:

```go
	humans.MCPObserver = mcpObserver(mcpobs.ServerHuman, tp, m)
```

Replace the room tools block (`:422-427`):

```go
	var tools http.Handler
	if roomToolsEnabled {
		rt := roomToolsServer(cfg, a, getenv, logStore, red, rw.watch, m, log)
		rt.Observer = mcpObserver(mcpobs.ServerRun, tp, m)
		tools = rt
	} else {
		log.Info(":8090 not started: roomTools.enabled is false")
	}
```

Add `"github.com/Smana/maku/internal/mcpobs"` to `broker.go`'s imports. Update the drain comment at `broker.go:74-76` to end "then :9090, the tracer provider and the metrics provider".

- [ ] **Step 4: Run and see them pass.**

```bash
go test ./internal/config -race -count=1
go test ./internal/app -run 'TestBrokerTracing|TestMCPObserver|TestRoomMCP|TestRoomToolsServerAuth' -race -count=1
go build ./...
```

Expected: both `ok`, and the build is silent.

- [ ] **Step 5: Commit.**

```bash
git add internal/config/config.go internal/config/config_test.go internal/app/tracing.go internal/app/tracing_test.go internal/app/broker.go
git commit -m "feat(broker): export the MCP servers' spans to tracing.otlpEndpoint"
```

---

## Task 7: the chart value `broker.tracing`

**Files:**
- Modify: `charts/maku/values.yaml:150-152` (after `roomTools.knowledge.networkPolicy`, before the `hardening` comment at `:153`)
- Modify: `charts/maku/values.schema.json:172-197` (add `tracing` beside `roomTools` in `broker.properties`)
- Modify: `charts/maku/templates/_helpers.tpl:289-290` (after `ap.knowledge`)
- Modify: `charts/maku/templates/broker-config.yaml` (after the `learning` block, before `ap.unsafe`)
- Modify: `charts/maku/templates/broker-cnp.yaml`, `charts/maku/templates/broker-netpol.yaml` (after each file's knowledge egress block)
- Modify: `charts/maku/tests/loadconfig/main.go:4,22,54-65`
- Modify: `charts/maku/tests/render.sh` (append before the final `[ "$fail" -eq 0 ] && echo PASS`)
- Regenerate: `internal/install/schema/maku.json`

**Interfaces:**
- Consumes: `config.Load`, `Config.Tracing.OTLPEndpoint` (Task 6); the script's helpers `ykind`, `ynone`, `bad`, `brokercfg`, `$q`, `$p`, `${imgs[@]}`, `${prod[@]}`, `$tmp` (`render.sh:17-36,96-105,192,748`).
- Produces: values `broker.tracing.otlpEndpoint` (string, `host:port`, default `""`) and `broker.tracing.networkPolicy.{to, port}`; rendered broker config key `tracing.otlpEndpoint`; one egress rule to the named peers on the endpoint's port, in both policy modes; `loadconfig broker-tracing`.

- [ ] **Step 1: Write the failing assertions.** Append to `charts/maku/tests/render.sh`, immediately before the last two lines (`[ "$fail" -eq 0 ] && echo PASS` and `exit "$fail"`):

```bash
# broker.tracing: the broker's own spans (its MCP servers'). Unset, the config carries no tracing key
# and no policy opens a flow; set, the config carries the endpoint (never its networkPolicy) and the
# broker's default-deny egress opens the endpoint's port to the named peers only.
for r in "$q" "$p"; do
  out="$r"
  ynone 'select(.kind=="ConfigMap" and .metadata.name=="room-broker-config") | .data."config.yaml" | from_yaml | select(has("tracing"))' 'tracing unset: the broker config carries no tracing key'
done
btr=(--set broker.tracing.otlpEndpoint=collector.obs.svc.corp.local:4317)
btc="$(helm template ap . -n agent-system "${imgs[@]}" "${prod[@]}" --set runController.enabled=false "${btr[@]}" \
  --set-json 'broker.tracing.networkPolicy.to=[{"matchLabels":{"io.kubernetes.pod.namespace":"obs","app.kubernetes.io/name":"collector"}}]')"
out="$btc"
ykind ConfigMap 'select(.metadata.name=="room-broker-config") | .data."config.yaml" | from_yaml | .tracing | (.otlpEndpoint == "collector.obs.svc.corp.local:4317" and (has("networkPolicy") | not))' 'tracing set: the broker config carries the endpoint, without its networkPolicy'
ykind CiliumNetworkPolicy 'select(.metadata.name=="room-broker") | .spec.egress[] | select(.toEndpoints[0].matchLabels."app.kubernetes.io/name" == "collector") | (.toEndpoints[0].matchLabels."io.kubernetes.pod.namespace" == "obs" and .toPorts[0].ports[0].port == "4317" and (.toEndpoints | length) == 1)' 'cilium: the broker reaches the collector peers on the endpoint port'
brokercfg "$btc" >"$tmp/broker-tracing.yaml"
go run ./tests/loadconfig broker-tracing "$tmp/broker-tracing.yaml" || fail=1
out="$(helm template ap . -n agent-system "${imgs[@]}" "${prod[@]}" --set runController.enabled=false --set networkPolicies.mode=kubernetes "${btr[@]}" \
  --set broker.tracing.networkPolicy.port=14317 \
  --set-json 'broker.tracing.networkPolicy.to=[{"namespaceSelector":{"matchLabels":{"kubernetes.io/metadata.name":"obs"}},"podSelector":{"matchLabels":{"app.kubernetes.io/name":"collector"}}}]')"
ykind NetworkPolicy 'select(.metadata.name=="room-broker") | .spec.egress[] | select(.to[0].podSelector.matchLabels."app.kubernetes.io/name" == "collector") | ((.to | length) == 1 and (.ports | length) == 1 and .ports[0].port == 14317)' 'kubernetes: the broker reaches the collector peers on networkPolicy.port only'
out="$(helm template ap . -n agent-system "${imgs[@]}" "${prod[@]}" --set runController.enabled=false --set networkPolicies.mode=none "${btr[@]}")"
ykind ConfigMap 'select(.metadata.name=="room-broker-config") | .data."config.yaml" | from_yaml | .tracing.otlpEndpoint == "collector.obs.svc.corp.local:4317"' 'mode none: the endpoint needs no peers'
bad 'broker.tracing.networkPolicy.to is empty' --set networkPolicies.mode=kubernetes "${btr[@]}"
bad 'broker.tracing.networkPolicy.to[0] sets toPorts' "${btr[@]}" \
  --set-json 'broker.tracing.networkPolicy.to=[{"toFQDNs":[{"matchName":"otel.example.com"}],"toPorts":[]}]'
bad 'broker.tracing.networkPolicy is set without broker.tracing.otlpEndpoint' \
  --set-json 'broker.tracing.networkPolicy.to=[{"matchLabels":{"app.kubernetes.io/name":"collector"}}]'
bad "at '/broker/tracing/otlpEndpoint'" --set broker.tracing.otlpEndpoint=http://collector.obs.svc.corp.local:4318
```

`brokercfg` (`render.sh:352`) prints a render's broker `config.yaml`, and `$tmp` (`:748`) is the script's scratch directory: both are in scope at the end of the file.

- [ ] **Step 2: Run it and see it fail.**

```bash
bash charts/maku/tests/render.sh
```

Expected: exit 1, with a schema refusal on the first `helm template` that sets `broker.tracing` only if the broker's schema is closed, else `FAIL: tracing set: the broker config carries the endpoint, without its networkPolicy`, `FAIL: cilium: the broker reaches the collector peers on the endpoint port`, a `loadconfig` usage error for `broker-tracing`, and the four `bad` cases reporting `must not render`.

- [ ] **Step 3: Implement.**

`charts/maku/values.yaml`, after `roomTools.knowledge.networkPolicy` (`:150-152`), at the indentation of `roomTools:` (two spaces, under `broker:`):

```yaml
  # The broker's own spans: one per request on its two MCP servers (POST /mcp and :8090), named
  # "mcp <method> <tool>", with the tool, the outcome, the client, the protocol generation and the
  # room id, never an argument or a result (docs/install/observability.md). Empty otlpEndpoint: no
  # span leaves the broker and nothing renders.
  #   otlpEndpoint   <service>.<namespace>.svc.<clusterDomain>:<port>, the collector's OTLP/gRPC
  #                  port, plaintext, the same form as maku-factory.config.tracing.otlpEndpoint,
  #                  e.g. collector.observability.svc.cluster.local:4317
  #   networkPolicy  the peers the broker's egress opens on that port, required in
  #                  networkPolicies.mode cilium and kubernetes, as roomTools.knowledge.networkPolicy:
  #                  cilium endpoint selectors or whole peers, kubernetes NetworkPolicy peers.
  #                  port overrides the endpoint's (the pod's port after service translation).
  tracing:
    otlpEndpoint: ""
    networkPolicy:
      to: []
      # port: 4317
```

`charts/maku/values.schema.json`, in `broker.properties`, immediately before `"roomTools": {` (`:172`):

```json
        "tracing": {
          "description": "The broker's own spans, its MCP servers': the collector's OTLP/gRPC host:port, and the peers the broker's egress opens on that port. An empty otlpEndpoint exports and renders nothing.",
          "type": "object",
          "additionalProperties": false,
          "properties": {
            "otlpEndpoint": {"type": "string", "pattern": "^([a-z0-9]([a-z0-9.-]*[a-z0-9])?:[0-9]{1,5})?$"},
            "networkPolicy": {
              "type": "object",
              "additionalProperties": false,
              "properties": {
                "to": {"type": "array", "items": {"type": "object"}},
                "port": {"type": "integer", "minimum": 1, "maximum": 65535}
              }
            }
          }
        },
```

`charts/maku/templates/_helpers.tpl`, after `ap.knowledge`'s `{{- end -}}` (`:289`):

```gotemplate

{{/*
broker.tracing, as JSON: {} when otlpEndpoint is unset, else {endpoint, port, to}. port is the
endpoint's, or networkPolicy.port; to the peers the broker's egress opens on it.
*/}}
{{- define "ap.brokerTracing" -}}
{{- $t := .Values.broker.tracing | default dict -}}
{{- $np := $t.networkPolicy | default dict -}}
{{- $to := $np.to | default list -}}
{{- if $t.otlpEndpoint -}}
{{- $port := regexFind "[0-9]+$" $t.otlpEndpoint -}}
{{- with $np.port }}{{ $port = toString . }}{{ end -}}
{{- range $i, $e := $to -}}
{{- if hasKey $e "toPorts" }}{{ fail (printf "broker.tracing.networkPolicy.to[%d] sets toPorts: the port is the endpoint's, or networkPolicy.port" $i) }}{{ end -}}
{{- end -}}
{{- if and (ne (include "ap.netMode" .) "none") (not $to) -}}
{{- fail (printf "broker.tracing.networkPolicy.to is empty: networkPolicies.mode %s denies the broker's egress to broker.tracing.otlpEndpoint but to these peers" (include "ap.netMode" .)) -}}
{{- end -}}
{{- dict "endpoint" $t.otlpEndpoint "port" $port "to" $to | toJson -}}
{{- else -}}
{{- if or $to $np.port -}}
{{- fail "broker.tracing.networkPolicy is set without broker.tracing.otlpEndpoint: set both, or neither" -}}
{{- end -}}
{}
{{- end -}}
{{- end -}}
```

`charts/maku/templates/broker-config.yaml`, after the `learning` block and before `{{- with include "ap.unsafe" . | fromJsonArray }}`:

```gotemplate
    {{- with (include "ap.brokerTracing" . | fromJson).endpoint }}
    # The MCP servers' spans (POST /mcp and :8090), batched to the collector over OTLP/gRPC.
    tracing:
      otlpEndpoint: {{ . | quote }}
    {{- end }}
```

`charts/maku/templates/broker-cnp.yaml`, after the knowledge egress block (its closing `{{- end }}`, before `{{- range (include "ap.webhooks" . | fromJson).egress }}`):

```gotemplate
    {{- with include "ap.brokerTracing" . | fromJson }}
    {{- $tport := .port }}
    {{- $selectors := list }}
    {{- $peers := list }}
    {{- range .to }}
    {{- if or (hasKey . "toFQDNs") (hasKey . "toCIDR") (hasKey . "toCIDRSet") (hasKey . "toEntities") (hasKey . "toEndpoints") }}
    {{- $peers = append $peers . }}
    {{- else }}
    {{- $selectors = append $selectors . }}
    {{- end }}
    {{- end }}
    {{- with $selectors }}
    # The trace collector (broker.tracing): its port, to the named endpoints only.
    - toEndpoints: {{- toYaml . | nindent 8 }}
      toPorts:
        - ports: [{port: {{ $tport | quote }}, protocol: TCP}]
    {{- end }}
    {{- range $peers }}
    # The trace collector (broker.tracing): its port, to this peer only.
    - {{- toYaml . | nindent 6 }}
      toPorts:
        - ports: [{port: {{ $tport | quote }}, protocol: TCP}]
    {{- end }}
    {{- end }}
```

`charts/maku/templates/broker-netpol.yaml`, after the knowledge egress block (before `{{- range (include "ap.webhooks" . | fromJson).egress }}`):

```gotemplate
    {{- with include "ap.brokerTracing" . | fromJson }}
    # The trace collector (broker.tracing): its port, to the named peers only.
    - to: {{- toYaml .to | nindent 8 }}
      ports: [{port: {{ .port }}, protocol: TCP}]
    {{- end }}
```

`charts/maku/tests/loadconfig/main.go`: add `|broker-tracing` to the list of cases in the doc comment (`:4`) and in the usage line (`:22`), and add a case after `broker-knowledge` (`:54-65`):

```go
	case "broker-tracing":
		// broker.tracing: the rendered block decodes strictly to the collector's host:port.
		load = func(p string) error {
			c, err := config.Load(p)
			if err != nil {
				return err
			}
			if c.Tracing.OTLPEndpoint != "collector.obs.svc.corp.local:4317" {
				return fmt.Errorf("tracing.otlpEndpoint %q, want the rendered endpoint", c.Tracing.OTLPEndpoint)
			}
			return nil
		}
```

Then regenerate the wizard's copy of the schema:

```bash
task install:schemas
```

- [ ] **Step 4: Run and see it pass.**

```bash
bash charts/maku/tests/render.sh
helm lint --strict charts/maku -f charts/maku/values-quickstart.yaml --set broker.image.tag='v0.0.0@sha256:0000' --set runController.image.tag='v0.0.0@sha256:0000' --set runController.images.harness.tag='v0.0.0@sha256:0000' --set runController.images.bridge.tag='v0.0.0@sha256:0000'
bash charts/agent-factory/tests/render.sh
```

Expected: `PASS` from both render scripts and `1 chart(s) linted, 0 chart(s) failed`. The umbrella's goldens are unchanged: an unset `broker.tracing` renders nothing. If `charts/agent-factory/tests/render.sh` reports a golden diff, the template renders something while unset: fix the template, do not regenerate the golden.

- [ ] **Step 5: Commit.**

```bash
git add charts/maku internal/install/schema/maku.json
git commit -m "feat(chart): broker.tracing sends the broker's spans to a collector"
```

---

## Task 8: reference docs and the contributor guide

**Files:**
- Modify: `website/content/docs/reference/metrics.md:14-21` (contents), `:46` (the older counter's row), and a new section after the room broker table
- Modify: `website/content/docs/install/observability.md:193-201` (the Traces table)
- Modify: `website/content/docs/reference/config.md:362-363` (the broker's key table, after `tls`)
- Modify: `AGENTS.md:115-138` (Observability), `:184-185` (package map)

No test of its own: `task docs` and `task site:check` (inside `task check`, Task 9) are the gate. Reader pages must not carry a design id, a cluster name or a status tag.

- [ ] **Step 1: `website/content/docs/reference/metrics.md`.**

In the contents list (`:14-21`), add under "Room broker metrics":

```markdown
  - [MCP server metrics](#mcp-server-metrics)
```

Replace the `maku_rooms_human_mcp_calls_total` row (`:46`) with:

```markdown
| `maku_rooms_human_mcp_calls_total` | counter | `tool`, `outcome` | **Deprecated, removed in the next minor release:** use [`maku_mcp_calls_total{server="human"}`](#mcp-server-metrics). `POST /mcp` tool calls: `ok`, `refused` (the tool's own refusal or a room read's) or `error`. A `room_tail` task counts `ok` when it is created and `error` when a read of it fails |
```

After the room broker table and before "Bridge stall and stub metrics", add:

```markdown
### MCP server metrics

Both of the broker's MCP servers count their tool calls on one family: `server="human"` is
[`POST /mcp`]({{< relref "/docs/reference/api.md#post-mcp" >}}), `server="run"` is the runs'
[`:8090`]({{< relref "/docs/reference/api.md#8090--room-tools" >}}).

| Metric | Type | Labels | Meaning |
|---|---|---|---|
| `maku_mcp_calls_total` | counter | `server` (`human`, `run`), `tool`, `outcome`, `client`, `generation` (`legacy`, `modern`) | One per `tools/call` that was authenticated and decoded. `tool` is the server's own name for the tool, or `unknown`; never the name the client sent. `outcome` is `ok`, `refused` (the tool or the server refused the call in words the model reads: a bad argument or a room the caller cannot read on `/mcp`, a tool outside the run's role on `:8090`), `tool_error` (the call ran and failed) or `protocol_error` (the answer was a JSON-RPC error: an unknown tool, bad params, `/mcp`'s rate limit). `client` is the client's own name, from `clientInfo.name` or else the `User-Agent`, mapped to `claude-code`, `opencode`, `codex`, `gemini-cli`, `cursor`, `copilot`, `maku` or `other`. `generation` is `modern` when the request names its protocol version in `_meta`, else `legacy`. A request refused before its message is read (401, 403, 413, `:8090`'s 429) is counted in `maku_rooms_rejected_actions_total` instead. A task read that fails counts `tool_error` under its tool |
| `maku_mcp_call_duration_seconds` | histogram | `server`, `tool`, `outcome` | The same calls, from the decoded request to the answer. Buckets reach 50 s; `:8090` ends a call at 15 s and `/mcp` at 25 s |
| `maku_mcp_waits_total` | counter | `mode` (`task`, `bounded`), `outcome` (`settled`, `needs_you`, `timeout`) | Waits on a task over `/mcp`. Registered; no series until the broker serves `wait` |
| `maku_mcp_questions_total` | counter | `mode` (`form`, `text`), `outcome` (`answered`, `abandoned`) | Planner questions put over `/mcp`. Registered; no series until the broker serves `answer` |
```

- [ ] **Step 2: `website/content/docs/install/observability.md`.** Change "Two components export spans over OTLP." (`:194`) to "Three components export spans over OTLP." and add a row to the table (`:196-201`), after the factory's:

```markdown
| The broker | One span per request on its two MCP servers (`POST /mcp` and `:8090`), named `mcp <method> <tool>`. It continues the caller's `traceparent`, read from the request's `_meta` first and the HTTP header second, and carries the tool, the outcome, the client, the protocol generation and the room id, never an argument, a result or an error's text | `maku.broker.tracing.otlpEndpoint`, as `host:port`, with the collector's pods in `maku.broker.tracing.networkPolicy.to` | OTLP/gRPC |
```

- [ ] **Step 3: `website/content/docs/reference/config.md`.** In the broker's key table, after the `tls` row (`:362`), add:

```markdown
| `tracing` | `{otlpEndpoint}`: the trace collector's OTLP/gRPC port as `host:port`, plaintext, in the cluster. Set, the broker exports one span per request on its MCP servers ([traces]({{< relref "/docs/install/observability.md#traces" >}})); the collector being unreachable loses spans, never the broker's start. Empty (the default): no span leaves the broker. The maku chart renders it from `broker.tracing.otlpEndpoint` and opens the port to `broker.tracing.networkPolicy.to` |
```

- [ ] **Step 4: `AGENTS.md`.**

In the Metrics bullet (`:117-127`), after the sentence "Scrapes carry `maku_rooms_*` … and `maku_factory_*` in the factory …", add: "The two MCP servers share `maku_mcp_*` (`mcp_*` in Go, `internal/metrics/mcp.go`), counted through `internal/mcpobs`."

Replace the Traces bullet (`:130-138`) with:

```markdown
- **Traces: the factory and the broker's MCP servers have them.** The factory emits one root span
  per task, and its spans reach the trace router with no allowlist (O-1 M3): ids, tier, phase and
  a reason code only, never issue text; `internal/factory/tracing` and the rooms client pin it.
  The rooms client adds a client span per broker call (`broker <method> <route>`, the room id,
  the status) on the same exporter, and sends W3C `traceparent` to the broker.
  The broker gives each request on `/mcp` and `:8090` a server span, `mcp <method> <tool>`
  (`internal/mcpobs`), that continues `traceparent` from the request's `_meta`, else from the HTTP
  header: the tool, the outcome, the client, the generation and the room id, on the provider
  `tracing.otlpEndpoint` configures (`internal/app/tracing.go`). The bridge, `:8443` and the store
  have no span yet. Spans carry ids, event types and codes, never payload text or an error message
  that could echo it.
```

In the package map, after the `internal/mcpwire` row (`:185`), add:

```markdown
| API | `internal/mcpobs` | one MCP request's observation on either server: the span `mcp <method> <tool>` and a tool call's count and duration; closed names only |
```

- [ ] **Step 5: Check the docs and commit.**

```bash
task docs && task site:check && task names
git add website/content/docs/reference/metrics.md website/content/docs/install/observability.md website/content/docs/reference/config.md AGENTS.md
git commit -m "docs: the maku_mcp_* series and the broker's MCP spans"
```

Expected: all three tasks exit 0.

---

## Task 9: the gate

- [ ] **Step 1: Run the whole gate.**

```bash
task check
```

Expected: exit 0. Typical first-run findings and their fix:

| Step | Finding | Fix |
|---|---|---|
| `tidy` | `go.mod` drift | none is expected (every import is already required); if `otlptracegrpc` moved between `require` blocks, run `go mod tidy` and commit |
| `lint` | `revive`: exported symbol without a doc comment | add the comment; every exported name above has one |
| `chart:check` | `git diff --exit-code -- … internal/install/schema` | `task install:schemas` was not committed (Task 7) |
| `docs` | a relative link or anchor does not resolve | the anchors used are `#mcp-server-metrics`, `#traces`, `#post-mcp`, `#8090--room-tools` |
| `docs` | a page's word ceiling (`hack/docs.sh`'s `ceiling`) | shorten the new `maku_mcp_calls_total` row; do not raise the ceiling |
| `docs` | `design id` or `status vocabulary` | a reader page (and `AGENTS.md`, which the script also reads) names a ruling such as a D-number, or says "planned": say what the thing does instead |

- [ ] **Step 2: Confirm the slice's two promises.**

```bash
go test ./internal/humanapi -run 'TestMCPCallsAreCountedAndTraced' -race -count=1 -v
go test ./internal/mcp -race -count=1
git diff origin/main --stat -- internal/mcp/server.go
```

Expected: the first passes and prints both `maku_mcp_calls_total` and `maku_rooms_human_mcp_calls_total` assertions as met (no `missing` line); the second passes with every pre-existing `:8090` test untouched; the diff shows `internal/mcp/server.go` changed only in `Server`, `ServeHTTP` and `call`.

- [ ] **Step 3: Commit anything the gate changed** (a regenerated file, a formatting fix), then stop. Do not push: the pull request is opened by whoever dispatched this plan, with `task check`'s exit code in its description.

```bash
git status --short
```

Expected: clean.

---

## Self-review (done while writing)

| Spec line (Observability, D13) | Task |
|---|---|
| `maku_mcp_calls_total{server, tool, outcome, client, generation}` | 2 (declared), 3 (recorded), 4 and 5 (call sites) |
| `maku_mcp_call_duration_seconds{server, tool, outcome}` | 2, 3 |
| `maku_mcp_waits_total{mode, outcome}`, `maku_mcp_questions_total{mode, outcome}` | 2 (declared and registered; increments are slice 4) |
| Span `mcp <method> <tool>`, `traceparent` from `_meta`, else the HTTP header; tool, outcome, client, generation, room | 1 (`_meta`), 3 (span), 4 and 5 (room, tool), 6 (provider) |
| `client` allow-list | 3 (`Client`), 2 (`mcpClients`) |
| `maku_rooms_human_mcp_calls_total` still emitted | 4 (`mcpCounted` keeps its `Add`; asserted in the test) |
| `:8090` otherwise unchanged | 5 (answers unchanged; whole package re-run) |
| Dashboards and alerts | not here: the ai-native-ref observability design |
