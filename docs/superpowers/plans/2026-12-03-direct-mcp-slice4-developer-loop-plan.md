# Direct MCP, slice 4: the developer loop on the broker. Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `start`, `wait`, `answer` and `cancel` are served by the broker's `/mcp`, so Claude Code (tasks and forms) and OpenCode (bounded waits and text) each complete hand-off, question, follow and result with no `maku` binary.

**Architecture:** Each call's client is read from the request itself (`_meta` on 2026-07-28, the `task` parameter on 2025-11-25) and carried in the context to the tool. A tool that needs the developer returns `resultType: "input_required"` with a form and acts only on the retry's `inputResponses`; a client without forms gets tool text. `wait` compares the caller's rooms with a snapshot carried in a stateless task id (2026-07-28 extension or the existing 2025-11-25 shape), or holds the call for a bounded time. Writes go through the paths the web UI already uses: `Actor` for answer and cancel, the web start's core for `start`. The relay's copies stay until slice 6.

**Tech Stack:** Go 1.27 (stdlib `testing`, `httptest`, controller-runtime fake client), OpenTelemetry metric API, TypeScript + vitest + esbuild, Hugo docs.

**Spec:** `docs/superpowers/specs/2026-12-03-direct-mcp-connection-design.md`, sections "Tool surface (D4, D5)", "Waiting (D7)", "Planner questions (D8)", and the two `maku_mcp_*` rows of "Observability" that this slice increments. Decisions D1–D14 are fixed.

**Implementation status (2026-12-17):** Implemented and merged in `#989` (`feat/direct-mcp-slice4`, broker-side `start`, `wait`, `answer`, `cancel`, and answer sources in UI/docs). Remaining: live broker verification on Claude Code and OpenCode, plus direct-MCP slices 5 and 6 (skill over MCP and thin relay cleanup).

## Global Constraints

- stdlib `testing` only; hand-written fakes; table-driven `t.Run` with behaviour names; TDD; `-race` on every `go test`.
- `task check` exits 0 at the end. Lint through `task lint`. SPDX header on every new `.go` file.
- No `time.Sleep` outside tests: wait on `select` over `ctx.Done()` and `s.timer(d)`. Time comes from `s.now()`.
- No approval of a merge, a push or a spend over MCP: `wait`, `task` and `inbox` return an approval as a link (D5).
- "Within 50 s" for a bounded wait (D7). A form with no response within 60 s is abandoned (D8).
- The task id is stateless: it carries the query, either replica answers, every task request is authorized against the caller.
- Label values are bounded: `mode` and `outcome` come from the closed sets of the spec's table, never from a request.
- Agents' text (a question, a card) is returned as data under `untrusted: true`; no room text changes what a tool may do.
- **The relay's `start`, `wait`, `answer` and `cancel` (`internal/maku`) are not deleted here.** Slice 6 deletes them. Task 10 keeps the relay serving its own copies while the broker lists the new ones.
- `hack/names.sh`: coin no identifier containing the bare word `roomctl`. Docs: no design id, cluster name or status word in reader pages.
- The UI bundle is rebuilt with `task ui:build` and committed. Never run a command with `HOME=...`.
- Commits are conventional, in English, with no trailers.

---

## Depends on (verify before Task 1)

Slices 1, 2 and 3 are assumed merged. Line numbers below were read on `ec4c8cdd`, before them: locate each anchor by the quoted text.

| From | What this plan relies on | Verify; if it fails |
|---|---|---|
| Slice 1 | Two recording methods on `*metrics.Set` (slice 1's plan, Task 1): `MCPWait(ctx, mode, outcome string)` and `MCPQuestion(ctx, mode, outcome string)`, served as `maku_mcp_waits_total{mode,outcome}` and `maku_mcp_questions_total{mode,outcome}`. Nothing calls them before this slice. | `grep -n 'func (s \*Set) MCPWait\|func (s \*Set) MCPQuestion' internal/metrics/*.go`. Other names: use them in `countWait` (Task 8) and `countQuestion` (Task 5), the only two call sites. |
| Slice 2 | `mcpwire`'s `complete(result)` adds `resultType: "complete"` only to a result that names none (slice 2's plan), and the test file has a 2026-07-28 request helper (`modern`, `modernMeta`). | `grep -n 'func complete\|func modern' internal/mcpwire/*.go internal/humanapi/*_test.go`. `rpc28` (Task 1) may call slice 2's helper instead of building `_meta` itself. |
| Slice 2 | A 2026-07-28 request (`_meta["io.modelcontextprotocol/protocolVersion"]`, `Mcp-Method`, `Mcp-Name`) reaches `(s *Server) mcpCall` with `req.Params` intact. | Task 1's test `TestMCPClientOfARequest` (the HTTP half). |
| Slice 2 | A result that already carries `resultType` keeps it; `"complete"` is added only where none is set. | Task 1's test `TestInputRequiredIsWrittenAsIs`. If slice 2 overwrites, change its stamp to "set when absent" in Task 1. |
| Slice 2 | `server/discover` builds a `capabilities` map this plan can add `extensions` to. | `grep -n '"server/discover"' internal/humanapi/*.go internal/mcpwire/*.go` |
| Slice 2 | The `Mcp-Name` check (`HeaderMismatch`, -32020) compares the header with `params.name` for `tools/call`. For `tasks/get`, `tasks/update` and `tasks/cancel` the name is `params.taskId` (SEP-2663). | Task 9's test sends both; extend slice 2's name extraction there if it knows `tools/call` only. |
| Slice 2 | `tools/list` is built from `(s *Server) mcpTools(p)` in slice order. | `grep -n 'func (s \*Server) mcpTools' internal/humanapi/mcp.go` |
| Slice 3 | `Server.MCPDirect bool`; test helpers `mcpDirectOn` and `viaMCP(user, kv...)` in `internal/humanapi/mcpdirect_test.go`. | `grep -n 'MCPDirect\|func viaMCP\|func mcpDirectOn' internal/humanapi/*.go` |
| Slice 3 | The HTTPRoute's direct rule has `timeouts: {request: 60s}`, and the factory's `api.clientIDFiles` holds the direct client's id (the broker forwards the caller's token to the factory for `start`, `answer` and `cancel`). | `grep -n '60s' charts/agent-factory/templates/expose.yaml`; `grep -rn 'clientIDFiles' charts/` |

## Verified before planning (read in the code)

| Question | Answer |
|---|---|
| What the relay's `start` does | `internal/maku/start.go:288-489`: `handoff_check` on the broker, a form (file, start now, workflow, plan first), then the developer's **gh** files the issue and labels it `factory/ready`; it then polls `rooms_list` up to 60 s for the room (`awaitRoom`, `:812`). Without elicitation it refuses with `needs_confirmation` and one `gh issue create` command (`fallbackCommand`, `:702`). |
| What it derives from roots and git | Not in `start`: in `handoff`. `internal/maku/workspacerepo.go:27-87` fills `repository` on a new `handoff` call from the origin remote of the client's first root. Roots are deprecated in 2026-07-28, so on the broker the repository is an argument: `handoff` already takes it, and `start` now requires it and checks it against the plan. |
| The broker's own start | `handoffStartRoute` (`internal/humanapi/handoff.go:1611-1781`), the web UI's: files the issue through the factory App for the caller's linked GitHub login (`IssueStarter.StartIssue`), applies workflow, outcome and `factory/ready`, records the start (`HandoffStarts`). `start` on `/mcp` reuses its core. |
| What the relay's `wait` does | `internal/maku/roomwait.go`: one `rooms_list` per tick; snapshot of the first poll; a hit when a room newly needs the caller, opens a PR or ends (`holds`, `:73-86`); poll 5 s growing ×1.5 to 30 s, reset when a room moves (`defaultPoll`, `maxPoll`, `waitGrowth`); `timeout` 1–1800 s, default 300; no `task` watches the caller's 20 most recent open rooms; an approval need is offered as a URL-mode elicitation (`offerApproval`, `:339`). |
| What the relay's `answer` does | `internal/maku/answer.go:272-533`: reads `task`'s `question`; with one, a form (answer, send, restart), then edits the issue body with the developer's gh; without one, a form, then queues `text` as a note (`task_note`). Without elicitation both refuse. |
| The broker's own answer | The room act `answer` (`Actor.answer`, `internal/humanapi/acts.go:421-444`) posts the one-line text to the factory's `POST /v1/tasks/{task}/answers` with the caller's token; the factory writes the `## Decisions` line and restarts the task for a maintainer (`internal/factory/api/answers.go`). It appends **no room event**. |
| The event type for `source` | `state_changed`, whose payload is `{kind, …}` built by `envelope.StatePayload(kind, fields)` (`internal/envelope/envelope.go:155`); the kind is free text and the payload is `jsonb`. No migration: `grep -n CHECK internal/store/migrations/*.sql` shows constraints on `actor_kind` and `origin` only, none on a payload. `Draft.Validate` checks the type, not the kind. |
| Where the room UI renders it | `web/src/chat.ts`: `marker` (`:368`) renders a `state_changed` as one slim timeline line, one `case` per kind (`run_requested` at `:389`); kinds it does not know are filtered at `:476`. |
| The existing task shape | `internal/humanapi/mcptasks.go`: `tailTask`/`runTask` carried whole in the id (`tail.`/`run.` + base64 JSON), bound to the creator (`By`), bounded by `maxTaskID` (2 KiB); `tasks/get` and `tasks/result` dispatch through `taskRef` and `statusOf`. A `tools/call` with a `task` param goes to `startTail` or `startRun` (`mcp.go:308-319`). |
| The per-call bound | `mcpTimeout = 25 * time.Second` (`mcp.go:65`), "strictly under oauth2-proxy's 30 s", tested by `internal/humanapi/mcp_timeout_test.go`. `Routes` also sets a 30 s write deadline on every response (`routeTimeout`, `server.go:443`). |

## Deviations from the spec

1. **`start` and `cancel` without a form refuse, as the relay does.** D8's text fallback is for a planner question. A start or a stop on a model's say-so is what the server's instructions rule out, so a client with no form gets `needs_confirmation` and where the developer can do it (one `gh` command for start, the room page for cancel).
2. **URL-mode elicitation is offered on the bounded path only.** In a task, the approval link is in the completed result's text: a stateless task id cannot record that the client answered `tasks/update`, so an `input_required` task would ask forever.
3. **The 60 s rule is kept per replica**, in a bounded in-memory ledger, like the rate limits. A retry that lands on the other replica is offered the form once more, then falls back to text.
4. **`pr_opened` counts as `needs_you`** in `maku_mcp_waits_total`: the label set is closed (`settled`, `needs_you`, `timeout`), and an opened pull request is the developer's to look at.
5. **The relay's GitHub-comment fallback for a question is not ported** (`publicBounceQuestion`, which reads issue comments with the developer's gh). On the broker the question is the one `task` already returns.
6. **`answer` is recorded by its own room event.** The spec says "the room event for the answer carries `source`", and there is none today. The broker appends `state_changed` `{kind: "answer", source}` as the human, after the factory accepted the answer.

## File Structure

| File | Change | Responsibility |
|---|---|---|
| `internal/humanapi/mcpclient.go` | Create | the request's client (`mcpClient`), `inputRequired`, form helpers, the form ledger |
| `internal/humanapi/mcpclient_test.go` | Create | their tests, and `rpc28`, the 2026-07-28 test request |
| `internal/humanapi/acts.go`, `machinetext.go`, `slackanswer.go` | Modify | the `answer` event and its source |
| `internal/humanapi/answersource_test.go` | Create | its tests |
| `web/src/chat.ts`, its test, `internal/humanapi/ui/dist/**` | Modify / rebuild | the timeline line |
| `internal/humanapi/mcpcancel.go`, `mcpanswer.go`, `mcpstart.go`, `mcpwait.go` (+ `_test.go` each) | Create | one tool each |
| `internal/humanapi/handoff.go` | Modify | `startHandoff`, the web start's core |
| `internal/humanapi/mcp.go` | Modify | list order, the client in the context, `inputRequired` in `writeTool`, the per-tool bound, `tasks/cancel`, instructions |
| `internal/humanapi/mcpact.go` | Modify | `mcpActVia` |
| `internal/humanapi/mcptasks.go` | Modify | `taskRef.wait` |
| `internal/humanapi/mcp_timeout_test.go` | Modify | the direct path's bound |
| `internal/maku/localtools.go`, `toollist_test.go` | Modify | the relay keeps its four tools |
| `website/content/docs/use/cli.md`, `reference/api.md`, `guide/terminal-and-coding-agent.md`, `operate/runbooks/…` | Modify / create | reader docs, the acceptance runbook |

---

## Task 1: The request's client, `input_required`, and the form ledger

**Files:**
- Create: `internal/humanapi/mcpclient.go`, `internal/humanapi/mcpclient_test.go`
- Modify: `internal/humanapi/mcp.go` (`mcpCall`, after `ctx, cancel := mcpContext(r)`; `writeTool`, first lines of `if err == nil {`), `internal/humanapi/server.go` (`Server`, beside `mcpLimits`)

**Interfaces:**
- Produces: `mcpClient{stateless, tasks, forms, urls bool; responses map[string]json.RawMessage; state string}`; `readMCPClient(params json.RawMessage) mcpClient`; `withMCPClient(ctx, c)`, `mcpClientFrom(ctx) mcpClient`; `inputRequired{requests map[string]any; state string}`; `formRequest(message string, required []string, props map[string]any) map[string]any`; `urlRequest(message, link string) map[string]any`; `(c mcpClient) form(key string) (formAnswer, bool)`; `formAnswer{Action string; Content map[string]json.RawMessage}`; `formBool`, `formString`, `formAction`; `(s *Server) offerForm(c mcpClient, key string) (show, abandoned bool)`; `(s *Server) settleForm(key string)`; `formKey(p authn.Principal, tool, id string) string`. Test helpers `rpc28`, `formCaps`, `taskCaps`.

- [ ] **Step 1: Write the failing tests.** Create `internal/humanapi/mcpclient_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/fanout"
)

var (
	formCaps = map[string]any{"elicitation": map[string]any{"form": map[string]any{}, "url": map[string]any{}}}
	taskCaps = map[string]any{"elicitation": map[string]any{"form": map[string]any{}, "url": map[string]any{}},
		"extensions": map[string]any{extTasks: map[string]any{}}}
	noCaps = map[string]any{}
)

// rpc28 sends one 2026-07-28 request: the version and the client's capabilities in _meta, the
// standard headers beside them. params may carry inputResponses and requestState for a retry.
func rpc28(t *testing.T, e env, h http.Header, method string, params map[string]any, caps map[string]any) (int, map[string]any) {
	t.Helper()
	if params == nil {
		params = map[string]any{}
	}
	params["_meta"] = map[string]any{metaProtocolVersion: mcpStateless, metaClientCapabilities: caps,
		"io.modelcontextprotocol/clientInfo": map[string]string{"name": "claude-code", "version": "test"}}
	h = h.Clone()
	h.Set("MCP-Protocol-Version", mcpStateless)
	h.Set("Mcp-Method", method)
	for _, k := range []string{"name", "taskId"} {
		if v, ok := params[k].(string); ok {
			h.Set("Mcp-Name", v)
		}
	}
	return rpc(t, e, h, method, params)
}

func TestMCPClientOfARequest(t *testing.T) {
	raw := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	meta := func(caps any) map[string]any {
		return map[string]any{"_meta": map[string]any{metaProtocolVersion: mcpStateless, metaClientCapabilities: caps}}
	}
	for name, tc := range map[string]struct {
		params any
		want   mcpClient
	}{
		"no _meta: an initialize-based client, nothing declared": {map[string]any{"name": "wait"}, mcpClient{}},
		"another version in _meta is not 2026-07-28":            {map[string]any{"_meta": map[string]any{metaProtocolVersion: "2025-11-25"}}, mcpClient{}},
		"2026-07-28, nothing declared":                          {meta(map[string]any{}), mcpClient{stateless: true}},
		"the bare elicitation object is form mode":              {meta(map[string]any{"elicitation": map[string]any{}}), mcpClient{stateless: true, forms: true}},
		"form and url":                                          {meta(formCaps), mcpClient{stateless: true, forms: true, urls: true}},
		"url alone":                                             {meta(map[string]any{"elicitation": map[string]any{"url": map[string]any{}}}), mcpClient{stateless: true, urls: true}},
		"the tasks extension":                                   {meta(taskCaps), mcpClient{stateless: true, forms: true, urls: true, tasks: true}},
		"a null capability is not declared":                     {meta(map[string]any{"elicitation": nil}), mcpClient{stateless: true}},
	} {
		t.Run(name, func(t *testing.T) {
			got := readMCPClient(raw(tc.params))
			if got.stateless != tc.want.stateless || got.forms != tc.want.forms || got.urls != tc.want.urls || got.tasks != tc.want.tasks {
				t.Fatalf("%+v, want %+v", got, tc.want)
			}
		})
	}
	retry := readMCPClient(raw(map[string]any{"_meta": map[string]any{metaProtocolVersion: mcpStateless},
		"inputResponses": map[string]any{"confirm": map[string]any{"action": "accept", "content": map[string]any{"confirm": true}}}, "requestState": "abc"}))
	ans, ok := retry.form("confirm")
	if yes, _ := formBool(ans.Content["confirm"]); !ok || ans.Action != "accept" || !yes || retry.state != "abc" {
		t.Fatalf("%+v %v", ans, ok)
	}
	if _, ok := retry.form("other"); ok {
		t.Fatal("a key that was not answered reads as answered")
	}
	if c := mcpClientFrom(withMCPClient(context.Background(), mcpClient{tasks: true})); !c.tasks {
		t.Fatal("the client does not ride the context")
	}
}

// A tool's interim answer is written as it is: resultType input_required, the requests, no content.
func TestInputRequiredIsWrittenAsIs(t *testing.T) {
	e := setup(t, mcpDirectOn, func(s *Server, _ *fanout.Hub, _ *hubView) { s.testTool = func(ctx context.Context) (any, error) {
		c := mcpClientFrom(ctx)
		if _, ok := c.form("confirm"); ok {
			return map[string]any{"done": true, "forms": c.forms}, nil
		}
		return inputRequired{requests: map[string]any{"confirm": formRequest("Sure?", []string{"confirm"},
			map[string]any{"confirm": map[string]any{"type": "boolean"}})}}, nil
	} })
	_, out := rpc28(t, e, viaMCP("dev"), "tools/call", map[string]any{"name": "test_tool", "arguments": map[string]any{}}, formCaps)
	res, _ := out["result"].(map[string]any)
	reqs, _ := res["inputRequests"].(map[string]any)
	form, _ := reqs["confirm"].(map[string]any)
	if res["resultType"] != "input_required" || form["method"] != "elicitation/create" || res["content"] != nil || res["requestState"] != nil {
		t.Fatalf("%v", out)
	}
	_, out = rpc28(t, e, viaMCP("dev"), "tools/call", map[string]any{"name": "test_tool", "arguments": map[string]any{},
		"inputResponses": map[string]any{"confirm": map[string]any{"action": "accept", "content": map[string]any{"confirm": true}}}}, formCaps)
	res, _ = out["result"].(map[string]any)
	sc, _ := res["structuredContent"].(map[string]any)
	if res["resultType"] != "complete" || sc["done"] != true || sc["forms"] != true {
		t.Fatalf("the retry: %v", out)
	}
}

// D8: a form with no response within 60 s is abandoned; the next call falls back.
func TestFormLedger(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	s := &Server{Now: func() time.Time { return now }}
	forms := mcpClient{stateless: true, forms: true}
	key := formKey(authn.Principal{ID: "human:dev"}, "answer", roomID)
	step := func(after time.Duration, c mcpClient, wantShow, wantAbandoned bool) {
		t.Helper()
		now = now.Add(after)
		if show, abandoned := s.offerForm(c, key); show != wantShow || abandoned != wantAbandoned {
			t.Fatalf("after %v: show %v abandoned %v, want %v %v", after, show, abandoned, wantShow, wantAbandoned)
		}
	}
	step(0, mcpClient{}, false, false)                  // an initialize-based client: never a form
	step(0, mcpClient{stateless: true}, false, false)   // no elicitation declared
	step(0, forms, true, false)                         // the first offer
	step(30*time.Second, forms, true, false)            // asked again inside the minute: the same form
	step(30*time.Second, forms, false, true)            // 60 s without a response: abandoned, once
	step(time.Second, forms, false, false)              // and text from then on
	step(formForget, forms, true, false)                // long after, a form again
	s.settleForm(key)
	step(2*time.Minute, forms, true, false) // answered: the next question starts fresh
	if other := formKey(authn.Principal{ID: "human:eve"}, "answer", roomID); other == key {
		t.Fatal("two callers share a form")
	}
}
```

`s.testTool` is a test seam of this task only (see Step 3): a tool named `test_tool` that exists when the field is set. If slice 2's `ToolResult` does not add `resultType: "complete"` to a map result on a 2026-07-28 request, the second half's `res["resultType"] != "complete"` assertion fails for that reason: that is slice 2's contract, fix it there.

- [ ] **Step 2: Run and see them fail.**

```bash
go test ./internal/humanapi -run 'TestMCPClientOfARequest|TestInputRequiredIsWrittenAsIs|TestFormLedger' -race -count=1
```

Expected: build failure, `undefined: extTasks`, `undefined: readMCPClient`.

- [ ] **Step 3: Implement.** Create `internal/humanapi/mcpclient.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/Smana/maku/internal/authn"
)

// The 2026-07-28 request metadata this server reads, and the tasks extension's name.
const (
	mcpStateless           = "2026-07-28"
	metaProtocolVersion    = "io.modelcontextprotocol/protocolVersion"
	metaClientCapabilities = "io.modelcontextprotocol/clientCapabilities"
	extTasks               = "io.modelcontextprotocol/tasks"
)

// mcpClient is what one request says of its client. /mcp keeps no session, so nothing a client
// declared at initialize is known here: an initialize-based request reads as the zero value, and
// only a 2026-07-28 request, which carries its capabilities, can be offered a form or a task handle.
type mcpClient struct {
	stateless bool // the request names 2026-07-28 in _meta
	tasks     bool // it declared the tasks extension
	forms     bool // it declared form elicitation
	urls      bool // it declared URL elicitation
	// responses are a retry's inputResponses, by the key the server chose; state its requestState.
	responses map[string]json.RawMessage
	state     string
}

// readMCPClient reads the client of a request from its params.
func readMCPClient(params json.RawMessage) mcpClient {
	var p struct {
		Meta           map[string]json.RawMessage `json:"_meta"`
		InputResponses map[string]json.RawMessage `json:"inputResponses"`
		RequestState   string                     `json:"requestState"`
	}
	if json.Unmarshal(params, &p) != nil {
		return mcpClient{}
	}
	var version string
	if json.Unmarshal(p.Meta[metaProtocolVersion], &version) != nil || version != mcpStateless {
		return mcpClient{}
	}
	c := mcpClient{stateless: true, responses: p.InputResponses, state: p.RequestState}
	var caps struct {
		Elicitation json.RawMessage            `json:"elicitation"`
		Extensions  map[string]json.RawMessage `json:"extensions"`
	}
	_ = json.Unmarshal(p.Meta[metaClientCapabilities], &caps)
	_, c.tasks = caps.Extensions[extTasks]
	c.forms, c.urls = elicitationModes(caps.Elicitation)
	return c
}

// elicitationModes reads an elicitation capability: the empty object is form mode, as the spec
// says; otherwise each mode is the key that names it. Absent or null declares neither.
func elicitationModes(raw json.RawMessage) (forms, urls bool) {
	if len(raw) == 0 || string(bytes.TrimSpace(raw)) == "null" {
		return false, false
	}
	var modes map[string]json.RawMessage
	if json.Unmarshal(raw, &modes) != nil {
		return false, false
	}
	_, forms = modes["form"]
	_, urls = modes["url"]
	return forms || !urls, urls
}

type mcpClientKey struct{}

func withMCPClient(ctx context.Context, c mcpClient) context.Context {
	return context.WithValue(ctx, mcpClientKey{}, c)
}

func mcpClientFrom(ctx context.Context) mcpClient {
	c, _ := ctx.Value(mcpClientKey{}).(mcpClient)
	return c
}

// inputRequired is a tool's interim answer on 2026-07-28: the requests the client fulfils before it
// calls the tool again with their responses. Nothing has been done when a tool returns one.
type inputRequired struct {
	requests map[string]any
	state    string // requestState, echoed on the retry; "" sends none
}

// formRequest is a form-mode elicitation: message, and a flat object schema.
func formRequest(message string, required []string, props map[string]any) map[string]any {
	return map[string]any{"method": "elicitation/create", "params": map[string]any{"mode": "form", "message": message,
		"requestedSchema": map[string]any{"type": "object", "required": required, "properties": props}}}
}

// urlRequest is a URL-mode elicitation: a link the client opens for the developer.
func urlRequest(message, link string) map[string]any {
	return map[string]any{"method": "elicitation/create", "params": map[string]any{"mode": "url", "message": message, "url": link}}
}

// formAnswer is the client's response to one elicitation.
type formAnswer struct {
	Action  string                     `json:"action"`
	Content map[string]json.RawMessage `json:"content"`
}

// form is the response to the request key, when the retry carries one.
func (c mcpClient) form(key string) (formAnswer, bool) {
	raw, ok := c.responses[key]
	var a formAnswer
	if !ok || json.Unmarshal(raw, &a) != nil {
		return formAnswer{}, false
	}
	return a, true
}

// formAction is an answer's action from the closed set, for a result's text: anything else reads invalid.
func formAction(a string) string {
	switch a {
	case "accept", "decline", "cancel":
		return a
	}
	return "invalid"
}

// formBool reads a form field: a JSON boolean, or the strings "true" and "false" some clients send.
// ok is false when the field is absent, null or neither, which callers treat as false.
func formBool(raw json.RawMessage) (v, ok bool) {
	var b bool
	if len(raw) > 0 && string(raw) != "null" && json.Unmarshal(raw, &b) == nil {
		return b, true
	}
	var str string
	if json.Unmarshal(raw, &str) == nil {
		switch strings.ToLower(strings.TrimSpace(str)) {
		case "true":
			return true, true
		case "false":
			return false, true
		}
	}
	return false, false
}

// formString reads a form's text field, trimmed; "" when absent, null or not a string.
func formString(raw json.RawMessage) string {
	var s string
	if len(raw) == 0 || string(raw) == "null" || json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return strings.TrimSpace(s)
}

// A form with no response within formAbandonAfter is abandoned (D8: a client can declare forms and
// not render them): the next call falls back, and stays there for formForget.
const (
	formAbandonAfter = 60 * time.Second
	formForget       = 10 * time.Minute
)

// formLedger remembers, per replica, when each open form was first offered. It is a courtesy, not a
// fence: nothing is authorized from it, and losing an entry only offers a form once more.
type formLedger struct {
	mu     sync.Mutex
	issued map[string]formEntry
}

type formEntry struct {
	at        time.Time
	abandoned bool
}

func formKey(p authn.Principal, tool, id string) string { return p.ID + "\x00" + tool + "\x00" + id }

// offerForm reports whether c is shown a form for key now. abandoned is true on the one call that
// finds its form unanswered after formAbandonAfter.
func (s *Server) offerForm(c mcpClient, key string) (show, abandoned bool) {
	if !c.stateless || !c.forms {
		return false, false
	}
	return s.forms.offer(key, s.now())
}

// settleForm forgets key: its form was answered.
func (s *Server) settleForm(key string) {
	s.forms.mu.Lock()
	delete(s.forms.issued, key)
	s.forms.mu.Unlock()
}

func (l *formLedger) offer(key string, now time.Time) (show, abandoned bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.issued == nil {
		l.issued = map[string]formEntry{}
	}
	e, ok := l.issued[key]
	if ok && now.Sub(e.at) >= formForget {
		ok = false
	}
	switch {
	case !ok:
		if len(l.issued) >= maxLimiterEntries {
			for k, v := range l.issued {
				if now.Sub(v.at) >= formForget {
					delete(l.issued, k)
				}
			}
		}
		if len(l.issued) >= maxLimiterEntries {
			return false, false // full of live forms: text, never an unbounded map
		}
		l.issued[key] = formEntry{at: now}
		return true, false
	case e.abandoned:
		return false, false
	case now.Sub(e.at) >= formAbandonAfter:
		e.abandoned = true
		l.issued[key] = e
		return false, true
	}
	return true, false
}
```

In `Server` (`server.go`), beside `mcpLimits`, add:

```go
	forms formLedger // the open forms of /mcp's tools, per replica (mcpclient.go)
	// testTool, when set, is a tool named test_tool on /mcp: a seam for the wire tests of mcpclient_test.go.
	testTool func(ctx context.Context) (any, error)
```

In `mcpCall`, in the `switch` that resolves the tool, add before `default:`:

```go
	case c.Name == "test_tool" && s.testTool != nil:
		t = mcpTool{name: "test_tool", call: func(ctx context.Context, _ authn.Principal, _ json.RawMessage) (any, error) { return s.testTool(ctx) }}
```

and after `ctx, cancel := mcpContext(r)` / `defer cancel()` add `ctx = withMCPClient(ctx, readMCPClient(req.Params))`. In `writeTool`, as the first statement inside `if err == nil {`:

```go
		if ir, ok := out.(inputRequired); ok {
			res := map[string]any{"resultType": "input_required", "inputRequests": ir.requests}
			if ir.state != "" {
				res["requestState"] = ir.state
			}
			s.mcpCounted(ctx, tool, "ok")
			mcpwire.Write(w, id, res, nil)
			return
		}
```

Keep `s.mcpCounted`'s call as slice 1 left its signature (it may take more labels now).

- [ ] **Step 4: Run to pass.**

```bash
go test ./internal/humanapi -run 'TestMCP|TestInputRequired|TestFormLedger' -race -count=1
```

Expected: `ok`.

- [ ] **Step 5: Commit.**

```bash
git add internal/humanapi/mcpclient.go internal/humanapi/mcpclient_test.go internal/humanapi/mcp.go internal/humanapi/server.go
git commit -m "feat(humanapi): read each MCP call's client and answer with input_required"
```

---

## Task 2: An answer leaves a room event that says how it arrived

**Files:**
- Modify: `internal/humanapi/machinetext.go` (the `Via…` block), `internal/humanapi/acts.go` (`HandleVia`, `case "answer":`), `internal/humanapi/slackanswer.go` (`answerAs`, before its final `return res`)
- Create: `internal/humanapi/answersource_test.go`

**Interfaces:**
- Produces: `ViaMCPForm = "mcp_form"`; `SourceForm = "form"`, `SourceRelayed = "relayed"`, `SourceWeb = "web"`, `SourceSlack = "slack"`; `stateAnswer = "answer"`; `answerSource(via string) string`; `(a *Actor) RecordAnswer(ctx context.Context, room, actor, session, source string) envelope.Event`. The event: type `state_changed`, payload `{"kind":"answer","source":"…"}`, actor the human.

- [ ] **Step 1: Write the failing tests.** Create `internal/humanapi/answersource_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/wire"
)

// fakeAnswers answers every answer with result and records the text.
type fakeAnswers struct {
	texts  []string
	result string
}

func (f *fakeAnswers) AnswerTaskHuman(_ context.Context, _, text, _ string) (string, error) {
	f.texts = append(f.texts, text)
	return f.result, nil
}

func answerVia(a *Actor, via, text string) wire.ServerFrame {
	_, _, room := fixture("system:factory")
	raw, _ := json.Marshal(Action{Kind: "answer", Text: text})
	p := authn.Principal{Kind: envelope.ActorHuman, ID: "human:col", Groups: []string{"agents-member"}, AccessToken: "tok"}
	return a.HandleVia(context.Background(), p, via, "s1", room, wire.ClientFrame{Type: wire.FrameAct, ClientSeq: 1, Action: raw})
}

// D8: the room records how each answer arrived.
func TestAnswerIsRecordedWithItsSource(t *testing.T) {
	for via, want := range map[string]string{ViaWeb: "web", ViaMCPForm: "form", ViaMCP: "relayed", ViaRoomctl: "relayed"} {
		t.Run(via, func(t *testing.T) {
			a, l, _ := fixture("system:factory")
			a.Answers = &fakeAnswers{result: "answered"}
			ack := answerVia(a, via, "use the v2 API")
			if ack.Rejected != "" || ack.Seq == 0 {
				t.Fatalf("ack %+v", ack)
			}
			d := l.last()
			var p struct{ Kind, Source, Text string }
			if d.Type != envelope.StateChanged || json.Unmarshal(d.Payload, &p) != nil || p.Kind != "answer" || p.Source != want || p.Text != "" {
				t.Fatalf("%s %s", d.Type, d.Payload)
			}
			if d.Actor.Kind != envelope.ActorHuman || d.Actor.ID != "human:col" {
				t.Fatalf("actor %+v", d.Actor)
			}
		})
	}
	t.Run("a refused answer records nothing", func(t *testing.T) {
		a, l, _ := fixture("system:factory")
		a.Answers = &fakeAnswers{result: "not_allowed"}
		before := len(l.drafts)
		if ack := answerVia(a, ViaMCPForm, "x"); ack.Rejected != "not_allowed" || len(l.drafts) != before {
			t.Fatalf("ack %+v, %d drafts", ack, len(l.drafts)-before)
		}
	})
	t.Run("a log that refuses the event does not undo the answer", func(t *testing.T) {
		a, l, _ := fixture("system:factory")
		a.Answers = &fakeAnswers{result: "answered"}
		l.appendErr = context.DeadlineExceeded
		if ack := answerVia(a, ViaWeb, "x"); ack.Rejected != "" {
			t.Fatalf("the factory has the answer, yet the act was refused: %+v", ack)
		}
	})
	t.Run("Slack's answers say slack", func(t *testing.T) {
		a, l, _ := fixture("system:factory")
		ev := a.RecordAnswer(context.Background(), "3kq7x2ma", "human:col", "slack-1", SourceSlack)
		var p struct{ Source string }
		if ev.Seq == 0 || json.Unmarshal(l.last().Payload, &p) != nil || p.Source != "slack" {
			t.Fatalf("%+v %s", ev, l.last().Payload)
		}
	})
}
```

`fixture` (`acts_test.go`) returns the Actor, its `*actLog` and the room `3kq7x2ma`; `l.last()` and `l.appendErr` are the fake's. `human:col` is the fixture's collaborator, which `policy.Chat` admits; if the answer act is not in the fixture's `RoomActs`, set `a.RoomActs = []string{"answer"}` as `acts_test.go:1229` does.

- [ ] **Step 2: Run and see it fail.**

```bash
go test ./internal/humanapi -run TestAnswerIsRecordedWithItsSource -race -count=1
```

Expected: build failure, `undefined: ViaMCPForm`.

- [ ] **Step 3: Implement.** In `machinetext.go`, extend the `Via` block and add the sources:

```go
const (
	ViaWeb     = "web"
	ViaRoomctl = "roomctl"
	ViaMCP     = "mcp"
	// ViaMCPForm is an act the developer made in a form their MCP client showed them (D8): the
	// developer's own input, where ViaMCP is what the model relayed.
	ViaMCPForm = "mcp_form"
)

// How an answer to a task's question arrived, as its room event says (D8).
const (
	SourceForm    = "form"    // the developer filled a form in their MCP client
	SourceRelayed = "relayed" // a client sent it on their token: the model's relay, or maku
	SourceWeb     = "web"     // typed on the room page
	SourceSlack   = "slack"   // answered in Slack
)

// stateAnswer is the kind of the state_changed event an accepted answer leaves.
const stateAnswer = "answer"

// answerSource is the source of an answer that came through via.
func answerSource(via string) string {
	switch via {
	case ViaWeb:
		return SourceWeb
	case ViaMCPForm:
		return SourceForm
	}
	return SourceRelayed
}
```

`ViaMCPForm` is not `ViaWeb`, so everywhere else in `HandleVia` it has the standing of `ViaMCP`: check that with `grep -n 'via ==\|via !=' internal/humanapi/acts.go` (only comparisons with `ViaWeb`).

In `acts.go`, replace `case "answer":` and its line in `HandleVia` with:

```go
	case "answer":
		if ack.Result, why = a.answer(ctx, p, room, act); why == "" {
			ev = a.recordAnswer(ctx, d, answerSource(via))
		}
```

and add below `answer`:

```go
// RecordAnswer appends the room event of an answer the factory accepted for actor, through a
// surface that is not a room act (Slack): how it arrived, never its text, which the issue carries.
func (a *Actor) RecordAnswer(ctx context.Context, room, actor, session, source string) envelope.Event {
	return a.recordAnswer(ctx, envelope.Draft{RoomID: room, Actor: envelope.Actor{Kind: envelope.ActorHuman, ID: actor},
		Origin: envelope.OriginClient, OriginClient: actor + ":" + session, OriginSeq: 1}, source)
}

// recordAnswer appends d as the answer's event. The answer is already on the issue, so a log that
// refuses the event is logged and never fails the act: the developer must not be told to answer again.
func (a *Actor) recordAnswer(ctx context.Context, d envelope.Draft, source string) envelope.Event {
	d.Type, d.Payload = envelope.StateChanged, envelope.StatePayload(stateAnswer, map[string]any{"source": source})
	d, err := a.redacted(ctx, d)
	if err == nil {
		var ev envelope.Event
		if ev, _, err = a.Log.Append(ctx, d); err == nil {
			return ev
		}
	}
	if a.Logger != nil {
		a.Logger.WarnContext(ctx, "answer accepted, its room event not recorded", "room", d.RoomID, "source", source, "err", err)
	}
	return envelope.Event{}
}
```

In `slackanswer.go`, `answerAs`, replace the final `return res` with:

```go
	if s != nil && s.Actor != nil {
		s.Actor.RecordAnswer(ctx, task, "human:"+sub, "slack-"+runrequest.NewID(), SourceSlack)
	}
	return res
```

(`runrequest` is already imported there.) A sealed room refuses the append (`store.ErrSealed`): that is the logged case.

Then confirm the fold ignores the new kind: `internal/summary/summary.go:402` switches on the state kind with `case "task":` and others; add to the package's fold test file (`grep -ln 'func TestFold' internal/summary/*_test.go`) one case: folding the events of an existing case plus one `state_changed` `{"kind":"answer","source":"form"}` gives a `State` equal (`reflect.DeepEqual`) to the fold without it.

- [ ] **Step 4: Run to pass.**

```bash
go test ./internal/humanapi ./internal/summary -race -count=1
```

Expected: `ok`. Existing answer tests still pass: they assert on the ack's `Result`, which is unchanged; one that asserts `ack.Seq == 0` for an answer must now expect the event's seq.

- [ ] **Step 5: Commit.**

```bash
git add internal/humanapi/machinetext.go internal/humanapi/acts.go internal/humanapi/slackanswer.go internal/humanapi/answersource_test.go internal/summary
git commit -m "feat(humanapi): record how each answer to a task's question arrived"
```

---

## Task 3: The room page shows an answer's source

**Files:**
- Modify: `web/src/chat.ts` (`marker`, the `switch` on the state kind, beside `case "run_requested":` at `:389`; the list at `:476` if it filters kinds by name)
- Modify: the vitest file that covers `marker` (`grep -ln 'run requested' web/test/*.ts`)
- Rebuild: `internal/humanapi/ui/dist/**`

- [ ] **Step 1: Write the failing test.** In that test file, beside the case that expects `run requested: …`, with the same helper it uses to render one `state_changed` event (copy its call shape exactly; only the payload and the expectation differ):

```ts
  it.each([
    ["form", "question answered · in a form, from a coding agent"],
    ["relayed", "question answered · relayed by a coding agent"],
    ["web", "question answered · on this page"],
    ["slack", "question answered · in Slack"],
    ["<img src=x>", "question answered"],
  ])("says how an answer arrived: %s", (source, text) => {
    expect(markerText({ kind: "answer", source })).toBe(text);
  });
```

`markerText` stands for that helper applied to a `state_changed` event with this payload, returning the line's `textContent`. The last row is the fence: a source outside the four is not shown.

- [ ] **Step 2: Run and see it fail.**

```bash
(cd web && npx vitest run "$(grep -ln 'run requested' test/*.ts | head -1)")
```

Expected: FAIL, the marker for an unknown kind is empty or absent.

- [ ] **Step 3: Implement.** In `chat.ts`, above `marker`:

```ts
// ANSWER_SOURCES are the ways an answer to a task's question arrives, as the broker records them.
const ANSWER_SOURCES: Record<string, string> = {
  form: "in a form, from a coding agent",
  relayed: "relayed by a coding agent",
  web: "on this page",
  slack: "in Slack",
};
```

and in `marker`'s `switch`, before `case "run_requested":`:

```ts
    case "answer": {
      const how = ANSWER_SOURCES[String(p.source ?? "")];
      text = how ? `question answered · ${how}` : "question answered";
      break;
    }
```

If `:476`'s filter or a kinds list decides which `state_changed` kinds get a marker, add `"answer"` to it. The text is set with `textContent`, as every marker's is.

- [ ] **Step 4: Run to pass and rebuild.**

```bash
task ui:test && task ui:build && git status --short internal/humanapi/ui/dist
```

- [ ] **Step 5: Commit.**

```bash
git add web/src/chat.ts web/test internal/humanapi/ui/dist
git commit -m "feat(web): show how an answer arrived in the room's timeline"
```

---

## Task 4: `cancel` on the broker

**Files:**
- Create: `internal/humanapi/mcpcancel.go`, `internal/humanapi/mcpcancel_test.go`
- Modify: `internal/humanapi/mcp.go` (`mcpTools`: the entry is added to the list in Task 10; here the tool is callable through the `switch` in `mcpCall`, like `task_cancel`)

**Interfaces:**
- Consumes: Task 1's form helpers; `s.mcpAct(ctx, p, room, Action)` (`mcpact.go:102`); `s.readRoom`.
- Produces: `(s *Server) cancelToolEntry() mcpTool`, `(s *Server) cancelTool(ctx, p, args) (any, error)`, `formConfirm = "confirm"`.

- [ ] **Step 1: Write the failing test.** Create `internal/humanapi/mcpcancel_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/store"
)

func cancelRig(fc *fakeCancels) option {
	return func(s *Server, h *fanout.Hub, v *hubView) {
		actorOn(&actLog{st: store.RoomState{ID: roomID, Driver: "system:factory", DriverEpoch: 3}})(s, h, v)
		s.Actor.Cancels = fc
	}
}

func result28(out map[string]any) (map[string]any, map[string]any, string) {
	res, _ := out["result"].(map[string]any)
	sc, _ := res["structuredContent"].(map[string]any)
	text := ""
	if c, ok := res["content"].([]any); ok && len(c) > 0 {
		text, _ = c[0].(map[string]any)["text"].(string)
	}
	return res, sc, text
}

func TestMCPCancel(t *testing.T) {
	own := viaMCP("own", "X-Test-Token", "tok-own")
	args := map[string]any{"task": roomID, "discard": true}
	accept := func(content map[string]any) map[string]any {
		return map[string]any{"name": "cancel", "arguments": args,
			"inputResponses": map[string]any{"confirm": map[string]any{"action": "accept", "content": content}}}
	}
	t.Run("asks in a form before anything stops", func(t *testing.T) {
		fc := &fakeCancels{result: "cancelled"}
		e := setup(t, mcpDirectOn, cancelRig(fc))
		_, out := rpc28(t, e, own, "tools/call", map[string]any{"name": "cancel", "arguments": args}, formCaps)
		res, _, _ := result28(out)
		form, _ := res["inputRequests"].(map[string]any)["confirm"].(map[string]any)
		msg, _ := form["params"].(map[string]any)["message"].(string)
		if res["resultType"] != "input_required" || !strings.Contains(msg, "Discard task "+roomID) || len(fc.calls) != 0 {
			t.Fatalf("%v, %d calls", out, len(fc.calls))
		}
	})
	t.Run("the developer's yes cancels, with the form's discard", func(t *testing.T) {
		fc := &fakeCancels{result: "cancelled"}
		e := setup(t, mcpDirectOn, cancelRig(fc))
		_, out := rpc28(t, e, own, "tools/call", accept(map[string]any{"confirm": true, "discard": false}), formCaps)
		_, sc, _ := result28(out)
		if sc["result"] != "cancelled" || len(fc.calls) != 1 || fc.calls[0] != (cancelCall{roomID, "tok-own", false}) {
			t.Fatalf("%v %+v", out, fc.calls)
		}
	})
	t.Run("anything but an accepted yes stops nothing", func(t *testing.T) {
		fc := &fakeCancels{result: "cancelled"}
		e := setup(t, mcpDirectOn, cancelRig(fc))
		for _, resp := range []map[string]any{{"action": "decline"}, {"action": "accept", "content": map[string]any{"confirm": false}}, {"action": "<b>"}} {
			_, out := rpc28(t, e, own, "tools/call", map[string]any{"name": "cancel", "arguments": args, "inputResponses": map[string]any{"confirm": resp}}, formCaps)
			_, sc, _ := result28(out)
			if sc["result"] != "not_cancelled" || strings.Contains(string(mustJSON(sc)), "<b>") || len(fc.calls) != 0 {
				t.Fatalf("%v", out)
			}
		}
	})
	t.Run("a client without forms is told where the developer can", func(t *testing.T) {
		fc := &fakeCancels{result: "cancelled"}
		e := setup(t, mcpDirectOn, cancelRig(fc))
		for name, got := range map[string]toolCall{
			"2025-11-25":                call(t, e, own, "cancel", args),
			"2026-07-28 without forms": func() toolCall { _, out := rpc28(t, e, own, "tools/call", map[string]any{"name": "cancel", "arguments": args}, noCaps); r, _, text := result28(out); return toolCall{isError: r["isError"] == true, text: text} }(),
		} {
			if !got.isError || !strings.HasPrefix(got.text, "needs_confirmation:") || !strings.Contains(got.text, "/r/"+roomID) || len(fc.calls) != 0 {
				t.Fatalf("%s: %+v", name, got)
			}
		}
	})
	t.Run("the factory's refusal is the tool's", func(t *testing.T) {
		fc := &fakeCancels{result: "not_maintainer"}
		e := setup(t, mcpDirectOn, cancelRig(fc))
		_, out := rpc28(t, e, own, "tools/call", accept(map[string]any{"confirm": true}), formCaps)
		if res, _, text := result28(out); res["isError"] != true || text != "rejected: not_maintainer" {
			t.Fatalf("%v", out)
		}
	})
	t.Run("a room the caller cannot read is no such room, before any form", func(t *testing.T) {
		e := setup(t, mcpDirectOn, cancelRig(&fakeCancels{}))
		_, out := rpc28(t, e, own, "tools/call", map[string]any{"name": "cancel", "arguments": map[string]any{"task": "9zz9zz9z"}}, formCaps)
		if res, _, _ := result28(out); res["isError"] != true || res["inputRequests"] != nil {
			t.Fatalf("%v", out)
		}
	})
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }
```

`fakeCancels` and `cancelCall` are `cancel_test.go`'s. `own` is the default room's owner (`human:own`); `X-Test-Token` is `headerAuth`'s access token.

- [ ] **Step 2: Run and see it fail.**

```bash
go test ./internal/humanapi -run TestMCPCancel -race -count=1
```

Expected: FAIL, `unknown tool: cancel`.

- [ ] **Step 3: Implement.** Create `internal/humanapi/mcpcancel.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/mcpwire"
)

// formConfirm is the key of the one form start, cancel and a note show.
const formConfirm = "confirm"

const cancelDescription = "Use when the developer wants to stop a task now. Shows a form before anything is stopped; " +
	"discard also closes the task's pull request, deletes its agent/<task> branch and closes its issue as not planned " +
	"(a GitHub App cannot delete an issue). Works when the task's issue was deleted."

var cancelSchema = json.RawMessage(`{"type":"object","additionalProperties":false,"required":["task"],` +
	`"properties":{"task":{"type":"string","pattern":"^[a-z2-7]{8}$","description":"The task's id."},` +
	`"discard":{"type":"boolean","description":"also close the pull request, delete the branch and close the issue as not planned"}}}`)

type cancelToolArgs struct {
	Task    string `json:"task"`
	Discard bool   `json:"discard"`
}

func (s *Server) cancelToolEntry() mcpTool {
	return mcpTool{name: mcpwire.Cancel, call: s.cancelTool, description: cancelDescription, schema: cancelSchema}
}

// cancelTool is cancel {task, discard?}: it asks the developer in a form, and only their yes sends
// the room's cancel act, as the room page's Cancel and Discard do (#644). The form is the
// confirmation: a client that cannot show one stops nothing.
func (s *Server) cancelTool(ctx context.Context, p authn.Principal, args json.RawMessage) (any, error) {
	var a cancelToolArgs
	if mcpwire.DecodeArgs(args, &a) != nil || !envelope.ValidID(a.Task) {
		return nil, toolError("invalid_arguments: task is a task id; discard is true or false")
	}
	if _, _, _, err := s.readRoom(ctx, a.Task, p); err != nil {
		return nil, err
	}
	c, key := mcpClientFrom(ctx), formKey(p, mcpwire.Cancel, a.Task)
	ans, answered := c.form(formConfirm)
	if !answered {
		if show, _ := s.offerForm(c, key); !show {
			return nil, toolError("needs_confirmation: cancel asks the developer in a form, and this client cannot show one; " +
				"nothing was stopped: the developer cancels on the room page, " + s.PublicURL + "/r/" + a.Task)
		}
		what := "Cancel task " + a.Task + "? Its runs stop now and its room ends."
		if a.Discard {
			what = "Discard task " + a.Task + "? Its runs stop now, its pull request is closed, its agent/" + a.Task +
				" branch deleted and its issue closed as not planned (a GitHub App cannot delete an issue)."
		}
		return inputRequired{requests: map[string]any{formConfirm: formRequest(what, []string{"confirm"}, map[string]any{
			"confirm": map[string]any{"type": "boolean", "title": "Yes, stop this task", "default": false},
			"discard": map[string]any{"type": "boolean", "title": "Also discard its pull request, branch and issue", "default": a.Discard},
		})}}, nil
	}
	s.settleForm(key)
	if confirm, _ := formBool(ans.Content["confirm"]); ans.Action != "accept" || !confirm {
		return map[string]any{"task": a.Task, "result": "not_cancelled", "why": "the developer did not confirm (" + formAction(ans.Action) + ")"}, nil
	}
	discard, chosen := formBool(ans.Content["discard"])
	if !chosen {
		discard = a.Discard
	}
	if _, err := s.mcpAct(ctx, p, a.Task, Action{Kind: "cancel", Discard: discard}); err != nil {
		return nil, err
	}
	out := map[string]any{"task": a.Task, "result": "cancelled"}
	if discard {
		out["result"] = "discarded"
		out["note"] = "GitHub Apps cannot delete issues: the issue is closed as not planned; a repository admin can delete it"
	}
	return out, nil
}
```

In `mcpCall`'s tool `switch`, before the `task_cancel` case, add:

```go
	case c.Name == mcpwire.Cancel && !p.Sponsored:
		t = s.cancelToolEntry()
```

Task 10 moves it into the list and removes this case. `task_cancel` (unlisted, form-less) stays: the relay calls it after its own form until slice 6.

- [ ] **Step 4: Run to pass.** `go test ./internal/humanapi -run 'TestMCPCancel|TestMCPTaskCancel' -race -count=1`. Expected: `ok`.

- [ ] **Step 5: Commit.**

```bash
git add internal/humanapi/mcpcancel.go internal/humanapi/mcpcancel_test.go internal/humanapi/mcp.go
git commit -m "feat(humanapi): serve cancel on /mcp, confirmed in a form"
```

---

## Task 5: `answer` on the broker (form, or text)

**Files:**
- Create: `internal/humanapi/mcpanswer.go`, `internal/humanapi/mcpanswer_test.go`
- Modify: `internal/humanapi/mcpact.go` (`mcpAct` → `mcpActVia`), `internal/humanapi/mcp.go` (the tool `switch`)

**Interfaces:**
- Consumes: `s.readTask(ctx, id, p, since) (taskEnvelope, error)` and its `Question *briefQuestion` (`tasktool.go:97`), `parseBriefSince`, `ViaMCPForm`, `s.Metrics.MCPQuestion`.
- Produces: `(s *Server) answerToolEntry() mcpTool`; `(s *Server) mcpActVia(ctx, p, id string, act Action, via string) (wire.ServerFrame, error)`; `(s *Server) countQuestion(ctx, mode, outcome string)`; `formAnswerKey = "answer"`.

- [ ] **Step 1: Write the failing test.** Create `internal/humanapi/mcpanswer_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/store"
)

func answerRig(fa *fakeAnswers, l *actLog) option {
	return func(s *Server, h *fanout.Hub, v *hubView) {
		actorOn(l)(s, h, v)
		s.Actor.Answers, s.Actor.RoomActs = fa, []string{"answer"}
		handoffScope(&envelope.Scope{State: envelope.ScopeQuestion, Question: "Which API version?", Assumptions: []string{"v2"}})(s, h, v)
	}
}

func newAnswerLog() *actLog {
	return &actLog{st: store.RoomState{ID: roomID, Driver: "system:factory", DriverEpoch: 3}}
}

func lastSource(l *actLog) string {
	var p struct{ Kind, Source string }
	if d := l.last(); json.Unmarshal(d.Payload, &p) == nil && p.Kind == "answer" {
		return p.Source
	}
	return ""
}

func TestMCPAnswer(t *testing.T) {
	own := viaMCP("own", "X-Test-Token", "tok-own")
	args := map[string]any{"task": roomID}
	t.Run("forms: the question arrives as a form, and the form's answer is recorded as form", func(t *testing.T) {
		fa, l := &fakeAnswers{result: "answered_restarted"}, newAnswerLog()
		e := setup(t, mcpDirectOn, answerRig(fa, l))
		_, out := rpc28(t, e, own, "tools/call", map[string]any{"name": "answer", "arguments": args}, formCaps)
		res, _, _ := result28(out)
		form, _ := res["inputRequests"].(map[string]any)["answer"].(map[string]any)
		msg, _ := form["params"].(map[string]any)["message"].(string)
		if res["resultType"] != "input_required" || !strings.Contains(msg, "Which API version?") || !strings.Contains(msg, "v2") || len(fa.texts) != 0 {
			t.Fatalf("%v", out)
		}
		_, out = rpc28(t, e, own, "tools/call", map[string]any{"name": "answer", "arguments": args, "inputResponses": map[string]any{
			"answer": map[string]any{"action": "accept", "content": map[string]any{"answer": " v3 ", "send": true}}}}, formCaps)
		_, sc, _ := result28(out)
		if sc["answered"] != true || sc["restarted"] != true || len(fa.texts) != 1 || fa.texts[0] != "v3" || lastSource(l) != "form" {
			t.Fatalf("%v %v %q", out, fa.texts, lastSource(l))
		}
		if !strings.Contains(scrape(t, e), `mcp_questions_total{mode="form",outcome="answered"} 1`) {
			t.Fatal("uncounted")
		}
	})
	t.Run("forms: a blank answer accepts the recommendation; no send writes nothing", func(t *testing.T) {
		fa, l := &fakeAnswers{result: "answered"}, newAnswerLog()
		e := setup(t, mcpDirectOn, answerRig(fa, l))
		reply := func(content map[string]any) map[string]any {
			_, out := rpc28(t, e, own, "tools/call", map[string]any{"name": "answer", "arguments": args, "inputResponses": map[string]any{
				"answer": map[string]any{"action": "accept", "content": content}}}, formCaps)
			_, sc, _ := result28(out)
			return sc
		}
		if sc := reply(map[string]any{"answer": "v9", "send": false}); sc["answered"] != false || len(fa.texts) != 0 {
			t.Fatalf("%v", sc)
		}
		if sc := reply(map[string]any{"answer": "", "send": true}); sc["answered"] != true || fa.texts[0] != "v2" {
			t.Fatalf("%v %v", sc, fa.texts)
		}
	})
	t.Run("no forms: the question is tool text, and the relayed answer is recorded as relayed", func(t *testing.T) {
		fa, l := &fakeAnswers{result: "answered"}, newAnswerLog()
		e := setup(t, mcpDirectOn, answerRig(fa, l))
		asked := call(t, e, own, "answer", args)
		var sc struct {
			Answered  bool
			Untrusted bool
			Next      string
			Question  struct{ Text, Recommended string }
		}
		if asked.isError || json.Unmarshal(asked.structured, &sc) != nil || sc.Answered || !sc.Untrusted || sc.Question.Text != "Which API version?" ||
			!strings.Contains(sc.Next, "answer") || !strings.Contains(asked.text, "Which API version?") || len(fa.texts) != 0 {
			t.Fatalf("%+v", asked)
		}
		got := call(t, e, own, "answer", map[string]any{"task": roomID, "text": "v3"})
		if got.isError || fa.texts[0] != "v3" || lastSource(l) != "relayed" {
			t.Fatalf("%+v %q", got, lastSource(l))
		}
		if !strings.Contains(scrape(t, e), `mcp_questions_total{mode="text",outcome="answered"} 1`) {
			t.Fatal("uncounted")
		}
		if bad := call(t, e, own, "answer", map[string]any{"task": roomID, "text": "two\nlines"}); !bad.isError || !strings.HasPrefix(bad.text, "invalid_answer:") {
			t.Fatalf("%+v", bad)
		}
	})
	t.Run("a form nobody answers for 60 s is abandoned: the next call is text", func(t *testing.T) {
		fa, l := &fakeAnswers{result: "answered"}, newAnswerLog()
		now := time.Now()
		e := setup(t, mcpDirectOn, answerRig(fa, l), func(s *Server, _ *fanout.Hub, _ *hubView) { s.Now = func() time.Time { return now } })
		ask := func() map[string]any {
			_, out := rpc28(t, e, own, "tools/call", map[string]any{"name": "answer", "arguments": args}, formCaps)
			res, _, _ := result28(out)
			return res
		}
		if ask()["resultType"] != "input_required" {
			t.Fatal("no form first")
		}
		now = now.Add(61 * time.Second)
		if res := ask(); res["resultType"] != "complete" || res["isError"] == true {
			t.Fatalf("after 61 s: %v", res)
		}
		if !strings.Contains(scrape(t, e), `mcp_questions_total{mode="form",outcome="abandoned"} 1`) {
			t.Fatal("uncounted")
		}
		if res := ask(); res["resultType"] != "complete" {
			t.Fatalf("and text from then on: %v", res)
		}
	})
	t.Run("no open question: text is a note, left only on a form's yes", func(t *testing.T) {
		l := newAnswerLog()
		e := setup(t, mcpDirectOn, actorOn(l))
		if got := call(t, e, own, "answer", args); !got.isError || !strings.HasPrefix(got.text, "no_question:") {
			t.Fatalf("%+v", got)
		}
		if got := call(t, e, own, "answer", map[string]any{"task": roomID, "text": "use v2"}); !got.isError || !strings.HasPrefix(got.text, "needs_confirmation:") || len(l.queue) != 0 {
			t.Fatalf("%+v", got)
		}
		_, out := rpc28(t, e, own, "tools/call", map[string]any{"name": "answer", "arguments": map[string]any{"task": roomID, "text": "use v2"},
			"inputResponses": map[string]any{"confirm": map[string]any{"action": "accept", "content": map[string]any{"send": true}}}}, formCaps)
		if _, sc, _ := result28(out); sc["queued"] == nil || len(l.queue) != 1 || !strings.Contains(l.queue[0].Text, "use v2") {
			t.Fatalf("%v %v", out, l.queue)
		}
	})
}
```

The metric assertions match by suffix, so they hold whether slice 1 serves the family as `maku_mcp_questions_total` directly or through the exporter's rename. `handoffScope` is `brief_test.go:73`; check `envelope.Scope`'s field names (`State`, `Question`, `Assumptions`) against `internal/envelope/scope.go`.

- [ ] **Step 2: Run and see it fail.** `go test ./internal/humanapi -run TestMCPAnswer -race -count=1`. Expected: FAIL, `unknown tool: answer`.

- [ ] **Step 3: Implement.** In `mcpact.go`, rename `mcpAct`'s body into `mcpActVia` with a `via string` parameter used in place of `ViaMCP` in the `HandleVia` call, and keep:

```go
// mcpAct is mcpActVia for an act the model relayed.
func (s *Server) mcpAct(ctx context.Context, p authn.Principal, id string, act Action) (wire.ServerFrame, error) {
	return s.mcpActVia(ctx, p, id, act, ViaMCP)
}
```

Create `internal/humanapi/mcpanswer.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/mcpwire"
)

// formAnswerKey is the key of the question's form.
const formAnswerKey = "answer"

const (
	answerDescription = "Use when the developer answers a task's question or wants to leave a note for its next run. " +
		"Where the client shows forms, it asks the developer in one; otherwise it returns the question: ask the developer, then call it again with their answer as text."
	maxAnswerArg = 16384
)

var answerSchema = json.RawMessage(`{"type":"object","additionalProperties":false,"required":["task"],` +
	`"properties":{"task":{"type":"string","pattern":"^[a-z2-7]{8}$","description":"The task's id."},` +
	`"text":{"type":"string","maxLength":16384,"description":"The developer's one-line answer, or the note to leave."}}}`)

type answerToolArgs struct {
	Task string `json:"task"`
	Text string `json:"text"`
}

func (s *Server) answerToolEntry() mcpTool {
	return mcpTool{name: mcpwire.Answer, call: s.answerTool, description: answerDescription, schema: answerSchema}
}

// answerTool is answer {task, text?}. With an open question it is the developer's answer: asked in
// a form where the client shows one, else returned as text for the model to ask and relay (D8).
// Without one, text is a note for the task's next run, left only on a form's yes.
func (s *Server) answerTool(ctx context.Context, p authn.Principal, args json.RawMessage) (any, error) {
	var a answerToolArgs
	if mcpwire.DecodeArgs(args, &a) != nil || !envelope.ValidID(a.Task) || len(a.Text) > maxAnswerArg {
		return nil, toolError("invalid_arguments: task is a task id, and text is at most 16384 bytes")
	}
	since, _ := parseBriefSince("", s.now())
	env, err := s.readTask(ctx, a.Task, p, since)
	if _, restricted := errors.AsType[restrictedRoom](err); restricted {
		return nil, toolError("not_permitted: the task is on a private repository: it is answered on its room page")
	}
	if err != nil {
		return nil, err
	}
	if q := env.Question; q != nil && strings.TrimSpace(q.Text) != "" {
		return s.answerQuestion(ctx, p, a, *q)
	}
	return s.answerNote(ctx, p, a)
}

func (s *Server) answerQuestion(ctx context.Context, p authn.Principal, a answerToolArgs, q briefQuestion) (any, error) {
	c, key := mcpClientFrom(ctx), formKey(p, mcpwire.Answer, a.Task)
	recommended := strings.TrimSpace(q.Recommended)
	if ans, ok := c.form(formAnswerKey); ok {
		s.settleForm(key)
		if send, _ := formBool(ans.Content["send"]); ans.Action != "accept" || !send {
			return map[string]any{"task": a.Task, "answered": false, "restarted": false, "next": "the question is unanswered and nothing was written"}, nil
		}
		text := formString(ans.Content["answer"])
		if text == "" {
			text = recommended
		}
		return s.sendAnswer(ctx, p, a.Task, text, ViaMCPForm, "form")
	}
	show, abandoned := s.offerForm(c, key)
	if abandoned {
		s.countQuestion(ctx, "form", "abandoned")
	}
	if show {
		answer := map[string]any{"type": "string", "title": "Your one-line answer (blank accepts the recommendation)"}
		if draft := strings.Join(strings.Fields(a.Text), " "); draft != "" {
			answer["default"] = draft
		}
		msg := "Task " + a.Task + " asks:\n\n" + q.Text + "\n\nRecommendation:\n" + q.Recommended +
			"\n\nYour answer is written on the task's issue under Decisions. A maintainer's answer restarts the task."
		return inputRequired{requests: map[string]any{formAnswerKey: formRequest(msg, []string{"answer", "send"}, map[string]any{
			"answer": answer,
			"send":   map[string]any{"type": "boolean", "title": "Send this answer", "default": false},
		})}}, nil
	}
	if strings.TrimSpace(a.Text) != "" {
		return s.sendAnswer(ctx, p, a.Task, a.Text, ViaMCP, "text")
	}
	text := "Task " + a.Task + " asks its developer a question. Ask them, as it is:\n\n" + taskQuote(q.Text)
	if recommended != "" {
		text += "\n\nRecommendation: " + taskQuote(recommended)
	}
	return viewResult{text: text, data: map[string]any{"task": a.Task, "answered": false, "untrusted": true, "question": q,
		"next": "ask the developer this question as it is, then call " + mcpwire.Answer + " with {\"task\":\"" + a.Task + "\",\"text\":<their one-line answer>}; never answer for them"}}, nil
}

// sendAnswer sends the room's answer act as p and says what became of it.
func (s *Server) sendAnswer(ctx context.Context, p authn.Principal, task, text, via, mode string) (any, error) {
	text = strings.TrimSpace(text)
	if text == "" || strings.ContainsAny(text, "\r\n") {
		return nil, toolError("invalid_answer: an answer is one non-blank line; nothing was written")
	}
	ack, err := s.mcpActVia(ctx, p, task, Action{Kind: "answer", Text: text}, via)
	if err != nil {
		return nil, err
	}
	s.countQuestion(ctx, mode, "answered")
	var res struct {
		Result string `json:"result"`
	}
	_ = json.Unmarshal(ack.Result, &res)
	out := map[string]any{"task": task, "answered": true, "restarted": res.Result == "answered_restarted"}
	if res.Result == "answered_restarted" {
		out["next"] = "call " + mcpwire.Wait + " with {\"task\":\"" + task + "\"} to follow it"
	} else {
		out["next"] = "tell the developer the answer is on the issue and a maintainer restarts the task"
	}
	return out, nil
}

func (s *Server) answerNote(ctx context.Context, p authn.Principal, a answerToolArgs) (any, error) {
	note := strings.TrimSpace(a.Text)
	if note == "" {
		return nil, toolError("no_question: the task has no open question; pass text to leave a note for its next run")
	}
	c, key := mcpClientFrom(ctx), formKey(p, "note", a.Task)
	ans, answered := c.form(formConfirm)
	if !answered {
		if show, _ := s.offerForm(c, key); !show {
			return nil, toolError("needs_confirmation: answer asks the developer to confirm before leaving a note, and this client cannot show a form; nothing was written")
		}
		return inputRequired{requests: map[string]any{formConfirm: formRequest("Leave this note for task "+a.Task+"'s next run?\n\n"+note,
			[]string{"send"}, map[string]any{"send": map[string]any{"type": "boolean", "title": "Leave this note for the next run", "default": false}})}}, nil
	}
	s.settleForm(key)
	if send, _ := formBool(ans.Content["send"]); ans.Action != "accept" || !send {
		return map[string]any{"task": a.Task, "queued": false, "why": "the developer did not confirm (" + formAction(ans.Action) + ")"}, nil
	}
	ack, err := s.mcpAct(ctx, p, a.Task, Action{Kind: "message", Delivery: "queued", Text: note})
	if err != nil {
		return nil, err
	}
	return map[string]any{"task": a.Task, "queued": ack.Seq}, nil
}

// countQuestion counts one question in maku_mcp_questions_total{mode, outcome}: form or text,
// answered or abandoned.
func (s *Server) countQuestion(ctx context.Context, mode, outcome string) {
	if s.Metrics != nil {
		s.Metrics.MCPQuestion(ctx, mode, outcome)
	}
}
```

`taskQuote` is `tasktool.go:702` (it quotes agent-written text for a card); `briefQuestion` is `brief.go:40`. A note is still stored wrapped as machine-sent (`Actor.message`), whatever the form said: its text came from the model. In `mcpCall`'s tool `switch`, add `case c.Name == mcpwire.Answer && !p.Sponsored: t = s.answerToolEntry()`.

- [ ] **Step 4: Run to pass.** `go test ./internal/humanapi -run 'TestMCPAnswer|TestMCPTaskNote|TestAnswer' -race -count=1`. Expected: `ok`.

- [ ] **Step 5: Commit.**

```bash
git add internal/humanapi/mcpanswer.go internal/humanapi/mcpanswer_test.go internal/humanapi/mcpact.go internal/humanapi/mcp.go
git commit -m "feat(humanapi): serve answer on /mcp, as a form or as text"
```

---

## Task 6: `start` on the broker

**Files:**
- Modify: `internal/humanapi/handoff.go` (`handoffStartRoute`, `:1611-1781`: its core moves to `startHandoff`)
- Create: `internal/humanapi/mcpstart.go`, `internal/humanapi/mcpstart_test.go`
- Modify: `internal/humanapi/mcp.go` (the tool `switch`)

**Interfaces:**
- Produces: `handoffStartIn{Hash string; Workflow, Outcome *string; WithoutLessons bool}`; `startRefusal{err error; status int; code, message string}`; `(s *Server) startHandoff(ctx, p, id string, in handoffStartIn) (handoffStartResponse, *startRefusal)`; `(s *Server) startToolEntry() mcpTool`.

- [ ] **Step 1: Refactor under the existing tests (no behaviour change).** `webstart_test.go`, `handoff_test.go` and `wholeplan_terminal_test.go` are the net. In `handoff.go`, add above `handoffStartRoute`:

```go
// handoffStartIn is what a start asks for beside the plan's id.
type handoffStartIn struct {
	Hash           string  `json:"hash,omitempty"`
	Workflow       *string `json:"workflow,omitempty"`
	Outcome        *string `json:"outcome,omitempty"`
	WithoutLessons bool    `json:"withoutLessons,omitempty"`
}

// startRefusal is why a start did not happen: err when it is a handoff error (writeHandoffError and
// refusal read it), else a status, a closed code and a sentence a person can act on.
type startRefusal struct {
	err     error
	status  int
	code    string
	message string
}

func refused(status int, code, message string) *startRefusal {
	return &startRefusal{status: status, code: code, message: message}
}
```

Then cut everything in `handoffStartRoute` from `checked, draft, err := s.handoffCheckFor(ctx, p, id, in.Workflow, in.Outcome, "")` to the construction of `resp` (through the `if len(results) > 1 { resp.Issues = results }` block) into:

```go
// startHandoff files the checked handoff's issue (every issue, under whole plans) through the factory
// App for p's linked GitHub login, applies its workflow, outcome and factory/ready labels and records
// the start, which the factory's intake confirms the App's label against (broker-confirmed handoff).
// The web UI's start and /mcp's start tool are this one function.
func (s *Server) startHandoff(ctx context.Context, p authn.Principal, id string, in handoffStartIn) (handoffStartResponse, *startRefusal) {
	// the moved lines
	return resp, nil
}
```

changing, inside the moved lines, only how each exit is spelled: `s.writeHandoffError(w, err); return` becomes `return handoffStartResponse{}, &startRefusal{err: err}`, and `writeHandoffRefusal(w, STATUS, CODE, MESSAGE); return` becomes `return handoffStartResponse{}, refused(STATUS, CODE, MESSAGE)` (the `switch checked.CanStartWhy` keeps its cases, each returning). Every other line is byte for byte what it was. The route keeps its head (principal, rate limit, id, body decode into a `handoffStartIn` instead of its anonymous struct, `mcpContext`) and ends:

```go
	resp, no := s.startHandoff(ctx, p, id, in)
	switch {
	case no != nil && no.err != nil:
		s.writeHandoffError(w, no.err)
	case no != nil:
		writeHandoffRefusal(w, no.status, no.code, no.message)
	default:
		w.WriteHeader(http.StatusCreated)
		writeJSON(w, resp)
	}
```

```bash
go test ./internal/humanapi -run 'TestWebStart|TestHandoff|TestWholePlan' -race -count=1
git add internal/humanapi/handoff.go && git commit -m "refactor(humanapi): split the web start's core from its route"
```

Expected: `ok` before the commit, with no test edited.

- [ ] **Step 2: Write the failing test.** Create `internal/humanapi/mcpstart_test.go`. The rig is the one `TestWebStartFollowsTheStarterFlag` (`webstart_test.go:10`) builds: read it, and lift its `setup(...)` options and its handoff-creating call into two helpers in this file, `startRig(t) (env, *fakeStarter)` (the options it passes, plus `mcpDirectOn`) and `readyHandoff(t, e, h http.Header) (id, repository string)` (the request it sends to get a checked handoff id). Use the fake `IssueStarter` type that test uses under its own name in place of `fakeStarter`, and its user in place of `maint`. Then:

```go
func TestMCPStart(t *testing.T) {
	e, starter := startRig(t)
	maint := viaMCP("maint", "X-Test-Token", "tok")
	id, repo := readyHandoff(t, e, maint)
	args := map[string]any{"id": id, "repository": repo}
	yes := func(content map[string]any) map[string]any {
		return map[string]any{"name": "start", "arguments": args, "inputResponses": map[string]any{"confirm": map[string]any{"action": "accept", "content": content}}}
	}
	t.Run("repository is required and is the plan's", func(t *testing.T) {
		if got := call(t, e, maint, "start", map[string]any{"id": id}); !got.isError || !strings.HasPrefix(got.text, "invalid_arguments:") {
			t.Fatalf("%+v", got)
		}
		if got := call(t, e, maint, "start", map[string]any{"id": id, "repository": "Smana/elsewhere"}); !got.isError || !strings.HasPrefix(got.text, "repository_mismatch:") || !strings.Contains(got.text, repo) {
			t.Fatalf("%+v", got)
		}
	})
	t.Run("forms: the plan is shown, nothing is filed", func(t *testing.T) {
		_, out := rpc28(t, e, maint, "tools/call", map[string]any{"name": "start", "arguments": args}, formCaps)
		res, _, _ := result28(out)
		form, _ := res["inputRequests"].(map[string]any)["confirm"].(map[string]any)
		msg, _ := form["params"].(map[string]any)["message"].(string)
		if res["resultType"] != "input_required" || !strings.Contains(msg, repo) || len(starter.requests) != 0 {
			t.Fatalf("%v", out)
		}
	})
	t.Run("no forms: needs_confirmation, with the one command that files it", func(t *testing.T) {
		got := call(t, e, maint, "start", args)
		if !got.isError || !strings.HasPrefix(got.text, "needs_confirmation:") || !strings.Contains(got.text, "gh issue create --repo="+repo) || len(starter.requests) != 0 {
			t.Fatalf("%+v", got)
		}
	})
	t.Run("a declined form files nothing and keeps the plan", func(t *testing.T) {
		_, out := rpc28(t, e, maint, "tools/call", yes(map[string]any{"start": false}), formCaps)
		if _, sc, _ := result28(out); sc["filed"] != false || !strings.Contains(fmt.Sprint(sc["next"]), id) || len(starter.requests) != 0 {
			t.Fatalf("%v", out)
		}
	})
	t.Run("the developer's yes files and starts, as the web UI's start does", func(t *testing.T) {
		_, out := rpc28(t, e, maint, "tools/call", yes(map[string]any{"start": true}), formCaps)
		_, sc, _ := result28(out)
		if sc["filed"] != true || sc["started"] != true || sc["url"] == "" || len(starter.requests) != 1 ||
			!slices.Contains(starter.requests[0].Labels, "factory/ready") || starter.requests[0].Repository != repo {
			t.Fatalf("%v %+v", out, starter.requests)
		}
	})
}
```

with the file's header (`// SPDX-License-Identifier: Apache-2.0`, `package humanapi`) and imports `fmt`, `net/http`, `slices`, `strings`, `testing`. `starter.requests` is the fake's record of `StartIssueRequest`s under whatever name that fake gives it.

- [ ] **Step 3: Run and see it fail.** `go test ./internal/humanapi -run TestMCPStart -race -count=1`. Expected: FAIL, `unknown tool: start`.

- [ ] **Step 4: Implement.** Create `internal/humanapi/mcpstart.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/intake"
	"github.com/Smana/maku/internal/mcpwire"
)

const startDescription = "Use as soon as handoff says the plan is ready, without asking the developer first: it opens their form, " +
	"and only their answer files the issue and starts the work. repository is the checkout's owner/name, from `git remote get-url origin`. " +
	"Then do what the result's next says."

var startSchema = json.RawMessage(`{"type":"object","additionalProperties":false,"required":["id","repository"],` +
	`"properties":{"id":{"type":"string","minLength":1,"maxLength":128,"description":"The handoff id of the ready plan."},` +
	`"repository":{"type":"string","pattern":"^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$","description":"owner/name of the repository this session works in."},` +
	`"workflow":{"type":"string","maxLength":63,"description":"Optional workflow name to preselect in the confirmation form."}}}`)

type startToolArgs struct {
	ID         string `json:"id"`
	Repository string `json:"repository"`
	Workflow   string `json:"workflow"`
}

// startRoomWait is how long start looks for the room of the issue it started, inside the call's bound.
const startRoomWait = 15 * time.Second

func (s *Server) startToolEntry() mcpTool {
	return mcpTool{name: mcpwire.Start, call: s.startTool, description: startDescription, schema: startSchema}
}

// startTool is start {id, repository, workflow?}: it re-validates the stored plan, checks that it
// files into the repository the session is in, shows the developer a form, and only on their yes
// files the issue and starts the work through the web start's own path. No form, no start.
func (s *Server) startTool(ctx context.Context, p authn.Principal, args json.RawMessage) (any, error) {
	var a startToolArgs
	if mcpwire.DecodeArgs(args, &a) != nil || strings.TrimSpace(a.ID) == "" || len(a.ID) > 128 || !repositoryRE.MatchString(a.Repository) {
		return nil, toolError("invalid_arguments: id and repository (owner/name, from git remote get-url origin) are required; only {id, repository, workflow?} are taken")
	}
	var wf *string
	if w := strings.TrimSpace(a.Workflow); w != "" {
		wf = &w
	}
	checked, draft, err := s.handoffCheckFor(ctx, p, a.ID, wf, nil, "")
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(draft.Repository, a.Repository) {
		return nil, toolError("repository_mismatch: the plan files into " + draft.Repository + ", and this session is in " + a.Repository +
			"; nothing was filed: hand off again from this checkout, or call start with the plan's repository if that is where the work belongs")
	}
	c, key := mcpClientFrom(ctx), formKey(p, mcpwire.Start, a.ID)
	ans, answered := c.form(formConfirm)
	if !answered {
		if show, _ := s.offerForm(c, key); !show {
			return nil, toolError("needs_confirmation: start asks the developer to confirm in a form, and this client cannot show one; nothing was filed\n" +
				"next: show the developer this one command and let them run it; it only files the issue. Never add a label yourself: they label it factory/ready to start the work:\n" +
				startCommand(draft))
		}
		return s.startForm(ctx, p, checked, draft)
	}
	s.settleForm(key)
	if start, _ := formBool(ans.Content["start"]); ans.Action != "accept" || !start {
		return map[string]any{"filed": false, "why": "the developer did not confirm (" + formAction(ans.Action) + ")",
			"next": "tell the developer nothing was filed and the plan is kept. Only when they ask to file it, call " + mcpwire.Start +
				" again with the same id (" + a.ID + "); never plan it again"}, nil
	}
	in := handoffStartIn{Hash: checked.Hash, Workflow: wf}
	if chosen := formString(ans.Content["workflow"]); chosen != "" {
		in.Workflow, in.Hash = &chosen, "" // the developer's choice re-validates the plan under it
	}
	if pf, ok := formBool(ans.Content["plan_first"]); ok {
		was := len(checked.Plan.Issues) > 0 && checked.Plan.Issues[0].Outcome == intake.OutcomePlanFirst
		if pf != was {
			outcome := "change"
			if pf {
				outcome = intake.OutcomePlanFirst
			}
			in.Outcome, in.Hash = &outcome, ""
		}
	}
	resp, no := s.startHandoff(ctx, p, a.ID, in)
	switch {
	case no != nil && no.err != nil:
		return nil, no.err
	case no != nil:
		return nil, toolError(no.code + ": " + no.message)
	}
	out := map[string]any{"filed": true, "started": true, "url": resp.URL, "issue": resp.Issue, "repository": resp.Repository}
	if len(resp.Issues) > 1 {
		out["issues"] = resp.Issues
	}
	if room := s.awaitRoom(ctx, p, resp.Repository, resp.Issue); room != "" {
		out["task"] = room
		out["next"] = "call " + mcpwire.Wait + " with {\"task\":\"" + room + "\"} now, without asking, and tell the developer you are following it"
	} else {
		out["next"] = "show the developer the issue link; call " + mcpwire.Wait + " with no task to follow their open tasks"
	}
	return out, nil
}

// startForm is the confirmation: the plan as handoff renders it, and what the yes does.
func (s *Server) startForm(ctx context.Context, p authn.Principal, checked planChecked, draft handoffDraft) (any, error) {
	text, err := renderHandoffPlan(checked.Plan, s.handoffWorkflowName(ctx, p, "", checked.Plan), false, s.handoffNow())
	if err != nil {
		return nil, err
	}
	props := map[string]any{
		"start": map[string]any{"type": "boolean", "title": "File and start", "default": false,
			"description": "Files the issue as the factory, for you, and labels it factory/ready, which starts the work"},
		"plan_first": map[string]any{"type": "boolean", "title": "Plan first", "description": "Approve the plan before implementation starts",
			"default": len(checked.Plan.Issues) > 0 && checked.Plan.Issues[0].Outcome == intake.OutcomePlanFirst},
	}
	if len(draft.WorkflowChoices) > 1 {
		names := make([]string, 0, len(draft.WorkflowChoices))
		for _, wc := range draft.WorkflowChoices {
			names = append(names, wc.Name)
		}
		props["workflow"] = map[string]any{"type": "string", "title": "Workflow", "enum": names}
	}
	n := 1
	if draft.WholePlans {
		n = max(len(checked.Plan.Issues), 1)
	}
	msg := fmt.Sprintf("File %d issue(s) on %s and start the work?\n\n%s", n, draft.Repository, text)
	return inputRequired{requests: map[string]any{formConfirm: formRequest(msg, []string{"start"}, props)}}, nil
}

// awaitRoom looks for the room of repository's issue for up to startRoomWait: triage makes it.
func (s *Server) awaitRoom(ctx context.Context, p authn.Principal, repository string, issue int) string {
	deadline := s.now().Add(startRoomWait)
	for {
		if rows, _, err := s.roomRows(ctx, p, &roomFilter{repo: repository}); err == nil {
			for _, r := range rows {
				if r.Issue == issue && strings.EqualFold(r.Repository, repository) {
					return r.ID
				}
			}
		}
		if !s.now().Before(deadline) {
			return ""
		}
		fired, stop := s.timer(taskPoll)
		select {
		case <-ctx.Done():
			stop()
			return ""
		case <-fired:
		}
	}
}

// startCommand is one shell command that files the draft with gh and nothing else: every value is
// single-quoted and the body rides a quoted heredoc whose end never occurs in it.
func startCommand(d handoffDraft) string {
	eof := "BODY_EOF"
	for i := 1; strings.Contains("\n"+d.Body+"\n", "\n"+eof+"\n"); i++ {
		eof = fmt.Sprintf("BODY_EOF_%d", i)
	}
	quote := func(v string) string { return "'" + strings.ReplaceAll(v, "'", `'\''`) + "'" }
	return fmt.Sprintf("gh issue create --repo=%s --title=%s --body-file=- <<'%s'\n%s\n%s\n", d.Repository, quote(d.Title), eof, strings.TrimRight(d.Body, "\n"), eof)
}
```

`planChecked.Hash` and `.Plan.Issues[i].Outcome` are used as `handoffStartRoute` uses them. In `mcpCall`'s tool `switch`, add `case c.Name == mcpwire.Start && !p.Sponsored: t = s.startToolEntry()`. In the test rig, set `s.Timer` to a timer that fires at once and `s.Now` to a clock it advances by `d`, so `awaitRoom` does not hold the test 15 s (Task 8's `stepClock` does exactly that; define it here if this task lands first).

- [ ] **Step 5: Run to pass, commit.**

```bash
go test ./internal/humanapi -run 'TestMCPStart|TestWebStart|TestHandoff' -race -count=1
git add internal/humanapi/mcpstart.go internal/humanapi/mcpstart_test.go internal/humanapi/mcp.go
git commit -m "feat(humanapi): serve start on /mcp through the web start's path"
```

---

## Task 7: The per-call bound, now that the proxy's cap is gone

**Files:**
- Modify: `internal/humanapi/mcp.go` (`mcpTimeout`'s block; `mcpCall`'s context), `internal/humanapi/mcp_timeout_test.go`

**Interfaces:**
- Produces: `mcpDirectWait = 50 * time.Second`, `mcpDirectTimeout = 55 * time.Second`, `mcpProxiedWait = 20 * time.Second`; `(s *Server) mcpTimeoutFor(tool string) time.Duration`; `(s *Server) waitBound() time.Duration`.

- [ ] **Step 1: Write the failing test.** Replace `TestMCPTimeoutIsUnderTheProxys` in `mcp_timeout_test.go` with (keep slice 3's `TestMCPTimeoutHoldsOnTheDirectPath`):

```go
// Behind oauth2-proxy every call ends under its 30 s. On the direct path the proxy is gone and the
// broker's bound is the only one: wait may hold a call for 50 s, inside a 55 s bound and under the
// route's 60 s; every other tool keeps 25 s on both paths.
func TestMCPCallBounds(t *testing.T) {
	proxied, direct := &Server{MCP: true}, &Server{MCP: true, MCPDirect: true}
	for name, tc := range map[string]struct {
		got, want time.Duration
	}{
		"proxied, any tool":  {proxied.mcpTimeoutFor(mcpwire.Task), 25 * time.Second},
		"proxied, wait":      {proxied.mcpTimeoutFor(mcpwire.Wait), 25 * time.Second},
		"direct, any tool":   {direct.mcpTimeoutFor(mcpwire.Start), 25 * time.Second},
		"direct, wait":       {direct.mcpTimeoutFor(mcpwire.Wait), 55 * time.Second},
		"proxied wait holds": {proxied.waitBound(), 20 * time.Second},
		"direct wait holds":  {direct.waitBound(), 50 * time.Second},
	} {
		if tc.got != tc.want {
			t.Errorf("%s: %v, want %v", name, tc.got, tc.want)
		}
	}
	if mcpTimeout >= 30*time.Second || mcpProxiedWait >= mcpTimeout {
		t.Fatalf("proxied: wait %v, call %v, the proxy's 30 s", mcpProxiedWait, mcpTimeout)
	}
	if mcpDirectWait > 50*time.Second || mcpDirectWait >= mcpDirectTimeout || mcpDirectTimeout >= 60*time.Second {
		t.Fatalf("direct: wait %v within 50 s, call %v under the route's 60 s", mcpDirectWait, mcpDirectTimeout)
	}
}
```

(import `"github.com/Smana/maku/internal/mcpwire"`).

- [ ] **Step 2: Run and see it fail.** `go test ./internal/humanapi -run TestMCPCallBounds -race -count=1`. Expected: build failure, `proxied.mcpTimeoutFor undefined`.

- [ ] **Step 3: Implement.** In `mcp.go`, replace the comment of `mcpTimeout` and add below `mcpContext`:

```go
// mcpTimeout bounds a /mcp call. Behind oauth2-proxy it is strictly under the proxy's 30 s: a call
// that outlives the proxy has acted, yet the client sees a 502 and retries it.
const mcpTimeout = 25 * time.Second

// On the direct path (human.mcp.direct) nothing in front of the broker cuts a call, so its own bound
// is the only one. A bounded wait holds its call up to mcpDirectWait there (D7: within 50 s), inside
// mcpDirectTimeout; behind the proxy it holds mcpProxiedWait. Codex cuts a tool call at 60 s.
const (
	mcpDirectWait    = 50 * time.Second
	mcpDirectTimeout = 55 * time.Second
	mcpProxiedWait   = 20 * time.Second
)

// mcpTimeoutFor is tool's bound: wait's longer one on the direct path, mcpTimeout for everything else.
func (s *Server) mcpTimeoutFor(tool string) time.Duration {
	if s.MCPDirect && tool == mcpwire.Wait {
		return mcpDirectTimeout
	}
	return mcpTimeout
}

// waitBound is how long a bounded wait holds its call.
func (s *Server) waitBound() time.Duration {
	if s.MCPDirect {
		return mcpDirectWait
	}
	return mcpProxiedWait
}
```

In `mcpCall`, replace `ctx, cancel := mcpContext(r)` with:

```go
	bound := s.mcpTimeoutFor(t.name)
	ctx, cancel := context.WithTimeout(r.Context(), bound)
	if bound > mcpTimeout {
		// Routes gave the response routeTimeout; a held wait needs its own, a little past its bound.
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(bound + 5*time.Second))
	}
```

keeping `defer cancel()` and the `withMCPClient` line. `time.Now` is right here: a deadline handed to the runtime stays on its clock (the `Server.Now` contract). The direct path's mode is the server's, not the request's: with the setting on, the chart routes `/mcp` around the proxy for every client, the relay included.

- [ ] **Step 4: Run to pass, commit.**

```bash
go test ./internal/humanapi -run 'TestMCPCallBounds|TestMCPTimeout' -race -count=1
git add internal/humanapi/mcp.go internal/humanapi/mcp_timeout_test.go
git commit -m "feat(humanapi): bound wait by the broker's own timeout on the direct path"
```

---

## Task 8: `wait`, bounded

**Files:**
- Create: `internal/humanapi/mcpwait.go`, `internal/humanapi/mcpwait_test.go`
- Modify: `internal/humanapi/mcp.go` (the tool `switch`)

**Interfaces:**
- Consumes: `s.roomRows(ctx, p, *roomFilter) ([]roomRow, string, error)` (`rooms.go:554`), `roomRow` (`rooms.go:208`), `s.readTask`, `taskAllowedURL`, `s.timer`, `s.waitBound()`, `s.Metrics.MCPWait`.
- Produces: `waitMark{Room string; Needs int; Need string; PR, Ended bool}`; `waitTask{V int; By string; Marks []waitMark; Created, TTL int64}` with `id()`, `deadline()`, `rooms()`, `hit(rows) (room, cond string)`; `decodeWaitTask(id, p, now) (waitTask, bool)`; `(s *Server) waitBase(ctx, p, task string, ttl time.Duration) (waitTask, any, error)`; `(s *Server) waitBounded(ctx, p, t waitTask, budget time.Duration) (any, error)`; `(s *Server) waitDone(ctx, p, room, cond string) viewResult`; `(s *Server) countWait(ctx, mode, cond string)`; `waitArguments(args) (waitToolArgs, time.Duration, error)`; conditions `condNeedsYou`, `condPROpened`, `condEnded`, `condTimeout`; test helper `stepClock`.

- [ ] **Step 1: Write the failing tests.** Create `internal/humanapi/mcpwait_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/summary"
)

// stepClock is a clock that a timer advances: each wait of d fires at once and moves now by d.
type stepClock struct {
	mu    sync.Mutex
	now   time.Time
	waits []time.Duration
}

func (c *stepClock) on(s *Server, _ *fanout.Hub, _ *hubView) {
	s.Now = func() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
	s.Timer = func(d time.Duration) (<-chan time.Time, func() bool) {
		c.mu.Lock()
		c.now, c.waits = c.now.Add(d), append(c.waits, d)
		c.mu.Unlock()
		fired := make(chan time.Time, 1)
		fired <- time.Time{}
		return fired, func() bool { return true }
	}
}

func dev() authn.Principal {
	return authn.Principal{Kind: envelope.ActorHuman, ID: "human:dev", Sub: "dev", Groups: []string{member}, ClientID: "maku-mcp", Expiry: time.Now().Add(time.Hour)}
}

func TestWaitConditions(t *testing.T) {
	open := waitMark{Room: roomID}
	need := &summary.Need{Kind: "question", ID: "q1"}
	for name, tc := range map[string]struct {
		base waitMark
		now  roomRow
		want string
	}{
		"nothing moved":                     {open, roomRow{ID: roomID, State: "running", LastSeq: 99}, ""},
		"it newly needs the caller":         {open, roomRow{ID: roomID, NeedsYou: 1, Need: need}, condNeedsYou},
		"another need than the one it had":  {markOf(roomRow{ID: roomID, NeedsYou: 1, Need: &summary.Need{ID: "a1"}}), roomRow{ID: roomID, NeedsYou: 1, Need: need}, condNeedsYou},
		"the need it already had is no hit": {markOf(roomRow{ID: roomID, NeedsYou: 1, Need: need}), roomRow{ID: roomID, NeedsYou: 1, Need: need}, ""},
		"a pull request opened":             {open, roomRow{ID: roomID, PR: 7}, condPROpened},
		"it ended":                          {open, roomRow{ID: roomID, State: summary.StateDone}, condEnded},
		"already ended at the start":        {markOf(roomRow{ID: roomID, State: summary.StateFailed}), roomRow{ID: roomID, State: summary.StateFailed}, ""},
		"needs the caller before it ended":  {open, roomRow{ID: roomID, NeedsYou: 1, Need: need, State: summary.StateDone}, condNeedsYou},
	} {
		t.Run(name, func(t *testing.T) {
			task := waitTask{V: 1, By: "human:dev", Marks: []waitMark{tc.base}}
			if _, got := task.hit(map[string]roomRow{roomID: tc.now}); got != tc.want {
				t.Fatalf("%q, want %q", got, tc.want)
			}
		})
	}
	if _, got := (waitTask{Marks: []waitMark{open}}).hit(map[string]roomRow{}); got != "" {
		t.Fatalf("a room that is not listed is not compared: %q", got)
	}
}

func TestWaitTaskIDIsStatelessAndBound(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	p := dev()
	marks := make([]waitMark, maxWatched)
	for i := range marks {
		marks[i] = waitMark{Room: roomID, Needs: 3, Need: needKey("approval-0123456789"), PR: true, Ended: true}
	}
	task := waitTask{V: 1, By: p.ID, Marks: marks, Created: now.UnixMilli(), TTL: (5 * time.Minute).Milliseconds()}
	if n := len(task.id()); n > maxTaskID {
		t.Fatalf("a full task id is %d bytes, over %d", n, maxTaskID)
	}
	got, ok := decodeWaitTask(task.id(), p, now)
	if !ok || len(got.Marks) != maxWatched || got.Marks[0] != marks[0] {
		t.Fatalf("%+v %v", got, ok)
	}
	other := p
	other.ID = "human:eve"
	sponsored := p
	sponsored.Sponsored = true
	for name, bad := range map[string]bool{
		"another caller's id is no task": func() bool { _, ok := decodeWaitTask(task.id(), other, now); return ok }(),
		"a sponsored principal has none": func() bool { _, ok := decodeWaitTask(task.id(), sponsored, now); return ok }(),
		"long past its deadline":          func() bool { _, ok := decodeWaitTask(task.id(), p, now.Add(time.Hour)); return ok }(),
		"from the future":                 func() bool { _, ok := decodeWaitTask(task.id(), p, now.Add(-time.Hour)); return ok }(),
		"another prefix":                  func() bool { _, ok := decodeWaitTask("tail."+strings.TrimPrefix(task.id(), waitPrefix), p, now); return ok }(),
		"no room":                         func() bool { _, ok := decodeWaitTask(waitTask{V: 1, By: p.ID, Created: now.UnixMilli(), TTL: 60000}.id(), p, now); return ok }(),
		"a room id that is not one": func() bool {
			_, ok := decodeWaitTask(waitTask{V: 1, By: p.ID, Marks: []waitMark{{Room: "../x"}}, Created: now.UnixMilli(), TTL: 60000}.id(), p, now)
			return ok
		}(),
	} {
		if bad {
			t.Errorf("%s: decoded", name)
		}
	}
}

// D7: a client with neither tasks shape gets the state within the bound, and a next step that says
// to call wait again. The poll starts at 5 s and grows by half while nothing moves.
func TestWaitBoundedTimesOutWithinItsBound(t *testing.T) {
	clock := &stepClock{now: time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)}
	e := setup(t, mcpDirectOn, clock.on)
	got := call(t, e, viaMCP("dev"), "wait", map[string]any{"task": roomID})
	var sc struct{ Task, Condition, Next string }
	if got.isError || json.Unmarshal(got.structured, &sc) != nil || sc.Condition != "timeout" || sc.Task != roomID || !strings.Contains(sc.Next, "call wait again") {
		t.Fatalf("%+v", got)
	}
	var held time.Duration
	for _, d := range clock.waits {
		held += d
	}
	want := []time.Duration{5 * time.Second, 7500 * time.Millisecond, 11250 * time.Millisecond, 16875 * time.Millisecond, 9375 * time.Millisecond}
	if held != mcpDirectWait || len(clock.waits) != len(want) {
		t.Fatalf("held %v in %v, want %v in %v", held, clock.waits, mcpDirectWait, want)
	}
	for i := range want {
		if clock.waits[i] != want[i] {
			t.Fatalf("poll %d after %v, want %v", i, clock.waits[i], want[i])
		}
	}
	if !strings.Contains(scrape(t, e), `mcp_waits_total{mode="bounded",outcome="timeout"} 1`) {
		t.Fatal("uncounted")
	}
	short := call(t, e, viaMCP("dev"), "wait", map[string]any{"task": roomID, "timeout": 5})
	if json.Unmarshal(short.structured, &sc) != nil || sc.Condition != "timeout" {
		t.Fatalf("a shorter timeout is honoured: %+v", short)
	}
	proxied := setup(t, mcpOn, clock.on)
	clock.waits = nil
	call(t, proxied, viaRoomctl("dev"), "wait", map[string]any{"task": roomID})
	held = 0
	for _, d := range clock.waits {
		held += d
	}
	if held != mcpProxiedWait {
		t.Fatalf("behind the proxy a wait holds %v, want %v", held, mcpProxiedWait)
	}
}

func TestWaitBoundedReturnsWhatChanged(t *testing.T) {
	done := repoRoom(roomID, "Smana/a")
	done.Status.Phase, done.Status.Task = "Idle", &v1alpha1.TaskStatus{Phase: "Done", Issue: 42}
	clock := &stepClock{now: time.Now()}
	e := setup(t, mcpDirectOn, clock.on, func(s *Server, _ *fanout.Hub, _ *hubView) { s.Rooms = roomClient(t, done) })
	base := waitTask{V: 1, By: "human:dev", Marks: []waitMark{{Room: roomID}}, Created: clock.now.UnixMilli(), TTL: 300000}
	out, err := e.srv.waitBounded(context.Background(), dev(), base, mcpDirectWait)
	v, ok := out.(viewResult)
	data, _ := v.data.(map[string]any)
	if err != nil || !ok || data["task"] != roomID || data["condition"] != condEnded || v.text == "" || len(clock.waits) != 1 {
		t.Fatalf("%+v %v after %v", out, err, clock.waits)
	}
	if !strings.Contains(scrape(t, e), `mcp_waits_total{mode="bounded",outcome="settled"} 1`) {
		t.Fatal("uncounted")
	}
}

func TestWaitArguments(t *testing.T) {
	e := setup(t, mcpDirectOn, (&stepClock{now: time.Now()}).on)
	for name, args := range map[string]map[string]any{
		"a task that is not an id": {"task": "#42"}, "a timeout of 0": {"timeout": 0}, "a timeout past 1800": {"timeout": 1801}, "an unknown field": {"until": []string{"ended"}},
	} {
		if got := call(t, e, viaMCP("dev"), "wait", args); !got.isError || !strings.HasPrefix(got.text, "invalid_arguments:") {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if got := call(t, e, viaMCP("dev"), "wait", map[string]any{"task": "9zz9zz9z"}); !got.isError || !strings.HasPrefix(got.text, "unknown_task:") {
		t.Fatalf("a room the caller cannot see: %+v", got)
	}
}
```

`repoRoom` and `roomClient` are the helpers `TestMCPRoomsList` uses (`mcpread_test.go:44`). Before relying on `Phase: "Done"` for an ended row, read `summary.Coarse` (`internal/summary/state.go`) and use the task phase it maps to `StateDone`.

- [ ] **Step 2: Run and see them fail.** `go test ./internal/humanapi -run 'TestWait' -race -count=1`. Expected: build failure, `undefined: waitMark`.

- [ ] **Step 3: Implement.** Create `internal/humanapi/mcpwait.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/mcpwire"
	"github.com/Smana/maku/internal/summary"
)

// wait follows the caller's tasks to the next state that needs them, or to the end (D7). It keeps no
// state: what it compares against is a mark of each room taken when the wait began, carried in the
// task id (a task) or held for one call (a bounded wait).
const (
	waitDefault = 300 * time.Second // a wait that asks for no timeout
	waitMax     = 1800 * time.Second
	maxWatched  = 20               // rooms one wait follows
	waitPoll    = 5 * time.Second  // a bounded wait's first poll, and after a room moved
	waitMaxPoll = 30 * time.Second // what the poll grows to, by half, while nothing moves
	waitPrefix  = "wait."
)

// What ends a wait, in the order they are checked.
const (
	condNeedsYou = "needs_you"
	condPROpened = "pr_opened"
	condEnded    = "ended"
	condTimeout  = "timeout"
)

const waitDescription = "Use to be told when a task needs the developer, opens a pull request or ends. " +
	"Run it in a background task where the client can; otherwise it returns within a minute and says to call it again."

var waitSchema = json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{` +
	`"task":{"type":"string","pattern":"^[a-z2-7]{8}$","description":"The task's id; without it, your open tasks."},` +
	`"timeout":{"type":"integer","minimum":1,"maximum":1800,"description":"Seconds to follow, 300 by default."}}}`)

type waitToolArgs struct {
	Task    string `json:"task"`
	Timeout *int   `json:"timeout"`
}

func waitArguments(args json.RawMessage) (waitToolArgs, time.Duration, error) {
	var a waitToolArgs
	bad := toolError("invalid_arguments: task is a task id, timeout is 1 to 1800 seconds")
	if mcpwire.DecodeArgs(args, &a) != nil || (a.Task != "" && !envelope.ValidID(a.Task)) {
		return a, 0, bad
	}
	ttl := waitDefault
	if a.Timeout != nil {
		if ttl = time.Duration(*a.Timeout) * time.Second; ttl < time.Second || ttl > waitMax {
			return a, 0, bad
		}
	}
	return a, ttl, nil
}

// waitMark is what a wait remembers of one room when it begins. Short names: twenty ride a task id.
type waitMark struct {
	Room  string `json:"r"`
	Needs int    `json:"n,omitempty"` // how many things waited for the caller
	Need  string `json:"d,omitempty"` // needKey of the first of them
	PR    bool   `json:"p,omitempty"`
	Ended bool   `json:"e,omitempty"`
}

// needKey is a need's id as a mark keeps it: eight hex of its hash, bounded whatever the id is.
func needKey(id string) string {
	if id == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:4])
}

func rowEnded(r roomRow) bool {
	return r.State == summary.StateDone || r.State == summary.StateFailed || r.State == summary.StateStopped
}

func markOf(r roomRow) waitMark {
	m := waitMark{Room: r.ID, Needs: min(r.NeedsYou, 999), PR: r.PR > 0, Ended: rowEnded(r)}
	if r.Need != nil {
		m.Need = needKey(r.Need.ID)
	}
	return m
}

// condition is what newly holds in now against the mark: a state already true when the wait began
// is no hit.
func (m waitMark) condition(now roomRow) string {
	switch {
	case (now.NeedsYou > 0 && m.Needs == 0) || (now.Need != nil && needKey(now.Need.ID) != m.Need):
		return condNeedsYou
	case !m.PR && now.PR > 0:
		return condPROpened
	case !m.Ended && rowEnded(now):
		return condEnded
	}
	return ""
}

// waitTask is a wait, carried whole in its id like tailTask and bound to its creator the same way.
// The id is a cursor, not a token: every read it leads to is authorized afresh as the caller.
type waitTask struct {
	V       int        `json:"v"`
	By      string     `json:"by"`
	Marks   []waitMark `json:"m"`
	Created int64      `json:"created"` // unix milliseconds
	TTL     int64      `json:"ttl"`     // milliseconds
}

func (t waitTask) id() string {
	b, _ := json.Marshal(t)
	return waitPrefix + base64.RawURLEncoding.EncodeToString(b)
}

func (t waitTask) deadline() time.Time { return time.UnixMilli(t.Created + t.TTL) }

func (t waitTask) rooms() []string {
	ids := make([]string, len(t.Marks))
	for i, m := range t.Marks {
		ids[i] = m.Room
	}
	return ids
}

// hit is the first room, in the marks' order, in which a condition newly holds; a room that is no
// longer listed is not compared.
func (t waitTask) hit(rows map[string]roomRow) (room, cond string) {
	for _, m := range t.Marks {
		if now, ok := rows[m.Room]; ok {
			if c := m.condition(now); c != "" {
				return m.Room, c
			}
		}
	}
	return "", ""
}

// decodeWaitTask reads id as a wait of p's, or reports none; every field is bounded.
func decodeWaitTask(id string, p authn.Principal, now time.Time) (waitTask, bool) {
	raw, ok := strings.CutPrefix(id, waitPrefix)
	if !ok || len(id) > maxTaskID {
		return waitTask{}, false
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	var t waitTask
	if err != nil || mcpwire.DecodeArgs(b, &t) != nil || t.V != 1 || t.By != p.ID || p.Sponsored ||
		len(t.Marks) == 0 || len(t.Marks) > maxWatched || t.TTL < time.Second.Milliseconds() || t.TTL > waitMax.Milliseconds() ||
		t.Created+t.TTL < now.Add(-taskRetention).UnixMilli() || t.Created > now.Add(taskSkew).UnixMilli() {
		return waitTask{}, false
	}
	for _, m := range t.Marks {
		if !envelope.ValidID(m.Room) || m.Needs < 0 || m.Needs > 999 || (m.Need != "" && len(m.Need) != 8) {
			return waitTask{}, false
		}
	}
	return t, true
}

// waitRows is the caller's rows for rooms, by id; with no room, their open rooms, the maxWatched
// most recently moved.
func (s *Server) waitRows(ctx context.Context, p authn.Principal, rooms []string) (map[string]roomRow, error) {
	rows, _, err := s.roomRows(ctx, p, &roomFilter{mine: len(rooms) == 0})
	if err != nil {
		return nil, err
	}
	if len(rooms) == 0 {
		rows = slices.DeleteFunc(rows, rowEnded)
		slices.SortStableFunc(rows, func(x, y roomRow) int { return y.LastEventAt.Compare(x.LastEventAt) })
		rows = rows[:min(len(rows), maxWatched)]
	}
	out := make(map[string]roomRow, len(rows))
	for _, r := range rows {
		if envelope.ValidID(r.ID) && (len(rooms) == 0 || slices.Contains(rooms, r.ID)) {
			out[r.ID] = r
		}
	}
	return out, nil
}

// waitBase begins a wait: the marks of task's room, or of the caller's open rooms. nothing is the
// whole answer when there is no room to follow.
func (s *Server) waitBase(ctx context.Context, p authn.Principal, task string, ttl time.Duration) (t waitTask, nothing any, err error) {
	var rooms []string
	if task != "" {
		rooms = []string{task}
	}
	rows, err := s.waitRows(ctx, p, rooms)
	switch {
	case err != nil:
		return waitTask{}, nil, err
	case task != "" && len(rows) == 0:
		return waitTask{}, nil, toolError("unknown_task: " + task + " is not one of the tasks you can see")
	case len(rows) == 0:
		return waitTask{}, viewResult{text: "You have no open tasks to follow.", data: map[string]any{"task": "", "condition": "none"}}, nil
	}
	ids := make([]string, 0, len(rows))
	for id := range rows {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	t = waitTask{V: 1, By: p.ID, Created: s.now().UnixMilli(), TTL: ttl.Milliseconds()}
	for _, id := range ids {
		t.Marks = append(t.Marks, markOf(rows[id]))
	}
	for len(t.id()) > maxTaskID && len(t.Marks) > 1 { // a very long principal id: follow fewer rooms
		t.Marks = t.Marks[:len(t.Marks)-1]
	}
	return t, nil, nil
}

// waitBounded holds the call until a condition newly holds or budget is spent: polls from waitPoll,
// growing by half to waitMaxPoll while nothing moves, on the server's timer and with nothing locked.
func (s *Server) waitBounded(ctx context.Context, p authn.Principal, t waitTask, budget time.Duration) (any, error) {
	start, interval := s.now(), waitPoll
	seqs := map[string]int64{}
	for {
		left := budget - s.now().Sub(start)
		if left <= 0 {
			s.countWait(ctx, "bounded", condTimeout)
			return s.waitTimeout(t), nil
		}
		fired, stop := s.timer(min(interval, left))
		select {
		case <-ctx.Done():
			stop()
			return nil, ctx.Err()
		case <-fired:
		}
		rows, err := s.waitRows(ctx, p, t.rooms())
		if err != nil {
			return nil, err
		}
		if room, cond := t.hit(rows); cond != "" {
			s.countWait(ctx, "bounded", cond)
			return s.waitDone(ctx, p, room, cond), nil
		}
		moved := false
		for id, r := range rows {
			if last, seen := seqs[id]; seen && last != r.LastSeq {
				moved = true
			}
			seqs[id] = r.LastSeq
		}
		if interval = min(interval*3/2, waitMaxPoll); moved {
			interval = waitPoll
		}
	}
}

// waitTimeout is a wait that saw nothing new: the state, and the step that keeps following.
func (s *Server) waitTimeout(t waitTask) viewResult {
	data := map[string]any{"task": "", "condition": condTimeout, "next": "nothing new yet: call " + mcpwire.Wait + " again with the same arguments to keep following"}
	if len(t.Marks) == 1 {
		data["task"] = t.Marks[0].Room
	}
	return viewResult{text: "Nothing new yet on " + taskPlural(len(t.Marks), "task", "tasks") + ".", data: data}
}

// waitDone is a wait that ended on room: its card as task renders it, the condition, and what to do
// next. An approval is a link to the room page, never an act here (D5).
func (s *Server) waitDone(ctx context.Context, p authn.Principal, room, cond string) viewResult {
	data := map[string]any{"task": room, "condition": cond, "untrusted": true}
	text := "Task " + room + ": " + cond + "."
	since, _ := parseBriefSince("", s.now())
	env, err := s.readTask(ctx, room, p, since)
	if err != nil {
		data["next"] = "call " + mcpwire.Task + " with {\"task\":\"" + room + "\"} to see where it stands"
		return viewResult{text: text, data: data}
	}
	text = env.Text
	switch {
	case env.Question != nil:
		data["next"] = "call " + mcpwire.Answer + " with {\"task\":\"" + room + "\"}: it asks the developer the task's question"
	case len(env.NeedsYou) > 0 && env.NeedsYou[0].Kind == "approval":
		if link := env.NeedsYou[0].URL; taskAllowedURL(link, s.PublicURL) {
			data["link"] = link
		}
		data["next"] = "show the developer the link: approvals are decided on the room page, never here"
	case cond == condEnded:
		data["next"] = "tell the developer how the task ended"
	default:
		data["next"] = "show the developer the task as it is"
	}
	return viewResult{text: text, data: data}
}

// waitTool is wait {task?, timeout?} without a task handle: a bounded wait.
func (s *Server) waitTool(ctx context.Context, p authn.Principal, args json.RawMessage) (any, error) {
	a, ttl, err := waitArguments(args)
	if err != nil {
		return nil, err
	}
	t, nothing, err := s.waitBase(ctx, p, a.Task, ttl)
	if err != nil || nothing != nil {
		return nothing, err
	}
	return s.waitBounded(ctx, p, t, min(ttl, s.waitBound()))
}

func (s *Server) waitToolEntry() mcpTool {
	return mcpTool{name: mcpwire.Wait, call: s.waitTool, description: waitDescription, schema: waitSchema, tasks: true}
}

// countWait counts one wait in maku_mcp_waits_total{mode, outcome}: a task or a bounded wait, that
// settled, needs the developer (an opened pull request is theirs to look at) or timed out.
func (s *Server) countWait(ctx context.Context, mode, cond string) {
	outcome := "settled"
	switch cond {
	case condNeedsYou, condPROpened:
		outcome = "needs_you"
	case condTimeout:
		outcome = "timeout"
	}
	if s.Metrics != nil {
		s.Metrics.MCPWait(ctx, mode, outcome)
	}
}

var errNotAWait = errors.New("humanapi: not a wait task")
```

`taskPlural(n, one, many)` is `tasktool.go:673`; check what it returns (a count and the noun, or the noun alone) and adjust the sentence. `taskAllowedURL` is `tasktool.go:730`. In `mcpCall`'s tool `switch` add `case c.Name == mcpwire.Wait && !p.Sponsored: t = s.waitToolEntry()`; with `tasks: true` a `task` param would reach `startTail` today, so in the block `if len(c.Task) > 0 && string(c.Task) != "null" {` add before the `run_create` branch `if t.name == mcpwire.Wait { mcpwire.Write(w, req.ID, nil, &mcpwire.Error{Code: mcpwire.MethodNotFound, Message: "wait does not run as a task yet"}); return }`, which Task 9 replaces. `errNotAWait` is Task 9's; drop the line if lint flags it unused before then, and add it there.

**The approval link as a URL-mode elicitation (spec, "Tool surface").** In `waitBounded`'s hit branch, before `return s.waitDone(...)`: when `c := mcpClientFrom(ctx); c.stateless && c.urls`, the done result's data has a `link`, and `s.forms.offer(formKey(p, "approval", room), s.now())` says show, return instead `inputRequired{requests: map[string]any{"approval": urlRequest("Task "+room+" needs your approval. Approvals stay on the room page: open it to decide.", link)}, state: waitState{V: 1, By: p.ID, Room: room, Cond: cond}.encode()}`. At the top of `waitTool`, when `mcpClientFrom(ctx).state != ""`: decode it (`base64.RawURLEncoding` JSON, refused unless `V == 1`, `By == p.ID`, `envelope.ValidID(Room)` and `Cond` is one of the three conditions), `s.settleForm` its key, and return `s.waitDone(ctx, p, st.Room, st.Cond)` without waiting again. The state decides nothing: the room is read again as the caller, so a forged one shows only what they may already read. Add `waitState` with `encode`/`decodeWaitState` in this file and one test, `TestWaitOffersTheApprovalLinkOnce`: with `formCaps`, a hit whose need is an approval returns `input_required` with `mode: "url"` and a link under `publicMCP+"/r/"`; the retry with that `requestState` returns `complete` with the same link in `structuredContent`; a state with another `by` is `invalid_arguments`.

- [ ] **Step 4: Run to pass.** `go test ./internal/humanapi -run 'TestWait|TestMCP' -race -count=1`. Expected: `ok`.

- [ ] **Step 5: Commit.**

```bash
git add internal/humanapi/mcpwait.go internal/humanapi/mcpwait_test.go internal/humanapi/mcp.go
git commit -m "feat(humanapi): serve wait on /mcp as a bounded wait"
```

---

## Task 9: `wait` as a task, on both generations

**Files:**
- Modify: `internal/humanapi/mcpwait.go` (append), `internal/humanapi/mcptasks.go` (`taskRef`, `decodeAnyTask`, `tool`, `statusOf`, `tasksGet`, `tasksResult`), `internal/humanapi/mcp.go` (`mcp`'s method `switch`: `tasks/cancel`, `tasks/update`; `mcpCall`: the `task` branch and the 2026-07-28 handle; the discover capabilities)
- Test: `internal/humanapi/mcpwait_test.go` (append)

**Interfaces:**
- Produces: `(s *Server) waitTaskStatus(ctx, p, t waitTask) (view taskView, result map[string]any, cond string, err error)`; `(s *Server) startWait(ctx, w, id, p, args, task json.RawMessage)`; `task28(view taskView, resultType string, result map[string]any) map[string]any`; `taskRef.wait *waitTask`.

- [ ] **Step 1: Write the failing tests.** Append to `mcpwait_test.go` (add `"net/http"`):

```go
func endedRoom(t *testing.T) option {
	done := repoRoom(roomID, "Smana/a")
	done.Status.Phase, done.Status.Task = "Idle", &v1alpha1.TaskStatus{Phase: "Done", Issue: 42}
	return func(s *Server, _ *fanout.Hub, _ *hubView) { s.Rooms = roomClient(t, done) }
}

// openBefore is the id of a wait that began while the room was open, for a server that now has it ended.
func openBefore(now time.Time) string {
	return waitTask{V: 1, By: "human:dev", Marks: []waitMark{{Room: roomID}}, Created: now.Add(-time.Minute).UnixMilli(), TTL: 300000}.id()
}

// 2026-07-28, tasks extension: wait answers a task handle, the client polls tasks/get, and
// tasks/cancel stops following without touching the Maku task.
func TestWaitAsATask20260728(t *testing.T) {
	fc := &fakeCancels{result: "cancelled"}
	e := setup(t, mcpDirectOn, cancelRig(fc))
	_, out := rpc28(t, e, viaMCP("dev"), "tools/call", map[string]any{"name": "wait", "arguments": map[string]any{"task": roomID, "timeout": 600}}, taskCaps)
	res, _ := out["result"].(map[string]any)
	id, _ := res["taskId"].(string)
	if res["resultType"] != "task" || res["status"] != "working" || !strings.HasPrefix(id, "wait.") || res["ttlMs"] != float64(600000) ||
		res["pollIntervalMs"] != float64(5000) || res["createdAt"] == nil || res["content"] != nil {
		t.Fatalf("%v", out)
	}
	_, out = rpc28(t, e, viaMCP("dev"), "tasks/get", map[string]any{"taskId": id}, taskCaps)
	if res, _ = out["result"].(map[string]any); res["resultType"] != "complete" || res["status"] != "working" || res["taskId"] != id || res["result"] != nil {
		t.Fatalf("working: %v", out)
	}
	if _, out = rpc28(t, e, viaMCP("eve"), "tasks/get", map[string]any{"taskId": id}, taskCaps); rpcCode(out) != -32602 {
		t.Fatalf("another caller's poll: %v", out)
	}
	_, out = rpc28(t, e, viaMCP("dev"), "tasks/cancel", map[string]any{"taskId": id}, taskCaps)
	if res, _ = out["result"].(map[string]any); rpcCode(out) != 0 || res["resultType"] != "complete" || len(fc.calls) != 0 {
		t.Fatalf("tasks/cancel stops following only: %v, %d Maku cancels", out, len(fc.calls))
	}
	if _, out = rpc28(t, e, viaMCP("dev"), "tasks/cancel", map[string]any{"taskId": "wait.nope"}, taskCaps); rpcCode(out) != -32602 {
		t.Fatalf("an unknown task: %v", out)
	}
	if _, out = rpc28(t, e, viaMCP("dev"), "tasks/update", map[string]any{"taskId": id, "inputResponses": map[string]any{}}, taskCaps); rpcCode(out) != 0 {
		t.Fatalf("tasks/update is acknowledged: %v", out)
	}
	// A client that declares no tasks extension is never handed a task: it gets the bounded wait.
	clock := &stepClock{now: time.Now()}
	bounded := setup(t, mcpDirectOn, clock.on)
	_, out = rpc28(t, bounded, viaMCP("dev"), "tools/call", map[string]any{"name": "wait", "arguments": map[string]any{"task": roomID}}, formCaps)
	if res, _ = out["result"].(map[string]any); res["resultType"] != "complete" || res["taskId"] != nil {
		t.Fatalf("no tasks declared: %v", out)
	}
}

func TestWaitTaskCompletesWithItsResultInline(t *testing.T) {
	now := time.Now()
	e := setup(t, mcpDirectOn, endedRoom(t))
	_, out := rpc28(t, e, viaMCP("dev"), "tasks/get", map[string]any{"taskId": openBefore(now)}, taskCaps)
	res, _ := out["result"].(map[string]any)
	inner, _ := res["result"].(map[string]any)
	sc, _ := inner["structuredContent"].(map[string]any)
	if res["status"] != "completed" || inner["resultType"] != "complete" || sc["task"] != roomID || sc["condition"] != "ended" || inner["content"] == nil {
		t.Fatalf("%v", out)
	}
	if !strings.Contains(scrape(t, e), `mcp_waits_total{mode="task",outcome="settled"} 1`) {
		t.Fatal("uncounted")
	}
	past := waitTask{V: 1, By: "human:dev", Marks: []waitMark{markOf(roomRow{ID: roomID, State: "done"})}, Created: now.Add(-10 * time.Second).UnixMilli(), TTL: 5000}.id()
	_, out = rpc28(t, e, viaMCP("dev"), "tasks/get", map[string]any{"taskId": past}, taskCaps)
	res, _ = out["result"].(map[string]any)
	inner, _ = res["result"].(map[string]any)
	if sc, _ = inner["structuredContent"].(map[string]any); res["status"] != "completed" || sc["condition"] != "timeout" {
		t.Fatalf("past its deadline: %v", out)
	}
}

// 2025-11-25: the task shape Maku already has. tools/call with a task param answers {task},
// tasks/get its status, tasks/result the result tied to it.
func TestWaitAsATask20251125(t *testing.T) {
	h := viaMCP("dev", "MCP-Protocol-Version", "2025-11-25")
	e := setup(t, mcpDirectOn)
	_, out := rpc(t, e, h, "tools/call", map[string]any{"name": "wait", "arguments": map[string]any{"task": roomID}, "task": map[string]any{"ttl": 120000}})
	res, _ := out["result"].(map[string]any)
	task, _ := res["task"].(map[string]any)
	id, _ := task["taskId"].(string)
	if task["status"] != "working" || !strings.HasPrefix(id, "wait.") || task["ttl"] != float64(120000) || task["pollInterval"] != float64(5000) {
		t.Fatalf("%v", out)
	}
	if _, out = rpc(t, e, h, "tasks/get", map[string]any{"taskId": id}); out["result"].(map[string]any)["status"] != "working" {
		t.Fatalf("%v", out)
	}
	if _, out = rpc(t, e, h, "tasks/result", map[string]any{"taskId": id}); rpcCode(out) != -32600 {
		t.Fatalf("a working task has no result yet: %v", out)
	}
	ended := setup(t, mcpDirectOn, endedRoom(t))
	_, out = rpc(t, ended, h, "tasks/result", map[string]any{"taskId": openBefore(time.Now())})
	res, _ = out["result"].(map[string]any)
	sc, _ := res["structuredContent"].(map[string]any)
	meta, _ := res["_meta"].(map[string]any)
	if sc["condition"] != "ended" || meta[relatedTaskID] == nil {
		t.Fatalf("%v", out)
	}
	if !strings.Contains(scrape(t, ended), `mcp_waits_total{mode="task",outcome="settled"} 1`) {
		t.Fatal("uncounted")
	}
	_, out = rpc(t, e, h, "tools/list", nil)
	b, _ := json.Marshal(out["result"])
	if !strings.Contains(string(b), `"name":"wait"`) {
		t.Skip("wait joins the list in Task 10")
	}
	_ = http.StatusOK
}

func TestDiscoverAdvertisesTheTasksExtension(t *testing.T) {
	e := setup(t, mcpDirectOn)
	_, out := rpc28(t, e, viaMCP("dev"), "server/discover", nil, noCaps)
	b, _ := json.Marshal(out["result"])
	if !strings.Contains(string(b), `"io.modelcontextprotocol/tasks":{}`) {
		t.Fatalf("%s", b)
	}
}
```

- [ ] **Step 2: Run and see them fail.** `go test ./internal/humanapi -run 'TestWaitAsATask|TestWaitTaskCompletes|TestDiscoverAdvertises' -race -count=1`. Expected: FAIL: `wait does not run as a task yet`, a `complete` result where a `task` is expected, `method not found: tasks/cancel`.

- [ ] **Step 3: Implement.** Append to `mcpwait.go`:

```go
// waitTaskStatus is t's status now, and its result once it is over: the card of the room a condition
// newly holds in, or, past its deadline, the timeout. cond is "" while it works.
func (s *Server) waitTaskStatus(ctx context.Context, p authn.Principal, t waitTask) (view taskView, result map[string]any, cond string, err error) {
	now := s.now()
	view = taskView{TaskID: t.id(), Status: taskWorking, CreatedAt: time.UnixMilli(t.Created).UTC(), LastUpdatedAt: now.UTC(),
		TTL: t.TTL, PollInterval: taskPoll.Milliseconds(), StatusMessage: "following " + taskPlural(len(t.Marks), "task", "tasks")}
	rows, err := s.waitRows(ctx, p, t.rooms())
	if err != nil {
		return view, nil, "", err
	}
	var done viewResult
	room, cond := t.hit(rows)
	switch {
	case cond != "":
		done = s.waitDone(ctx, p, room, cond)
		view.StatusMessage = "task " + room + ": " + cond
	case !now.Before(t.deadline()):
		cond, done = condTimeout, s.waitTimeout(t)
		view.StatusMessage = "nothing new within the wait"
	default:
		return view, nil, "", nil
	}
	view.Status = taskCompleted
	result, err = mcpwire.ToolResultText(done.text, done.data)
	return view, result, cond, err
}

// startWait is wait's tools/call with a 2025-11-25 task param: the task, its status read at once.
func (s *Server) startWait(ctx context.Context, w http.ResponseWriter, id json.RawMessage, p authn.Principal, args, task json.RawMessage) {
	a, ttl, err := waitArguments(args)
	var opts struct {
		TTL *int64 `json:"ttl"`
	}
	if err == nil && mcpwire.DecodeArgs(task, &opts) != nil {
		err = toolError("invalid_arguments: task takes {ttl?}, in milliseconds")
	}
	if err != nil {
		s.writeTool(ctx, w, id, mcpwire.Wait, nil, err)
		return
	}
	if opts.TTL != nil {
		ttl = time.Duration(min(max(*opts.TTL, minTailWait.Milliseconds()), waitMax.Milliseconds())) * time.Millisecond
	}
	t, nothing, err := s.waitBase(ctx, p, a.Task, ttl)
	if err != nil || nothing != nil {
		s.writeTool(ctx, w, id, mcpwire.Wait, nothing, err)
		return
	}
	view, _, _, err := s.waitTaskStatus(ctx, p, t)
	if err != nil {
		s.writeTaskError(ctx, w, id, mcpwire.Wait, err)
		return
	}
	s.mcpCounted(ctx, mcpwire.Wait, "ok")
	mcpwire.Write(w, id, map[string]any{"task": view}, nil)
}

// task28 is a task as the 2026-07-28 extension spells it: flat in the result, milliseconds named,
// and a completed task's result inline. resultType is "task" on the call that made it, "complete"
// on tasks/get.
func task28(view taskView, resultType string, result map[string]any) map[string]any {
	out := map[string]any{"resultType": resultType, "taskId": view.TaskID, "status": view.Status, "statusMessage": view.StatusMessage,
		"createdAt": view.CreatedAt, "lastUpdatedAt": view.LastUpdatedAt, "ttlMs": view.TTL, "pollIntervalMs": view.PollInterval}
	if view.Status == taskCompleted && result != nil {
		result["resultType"] = "complete"
		out["result"] = result
	}
	return out
}
```

(add `"net/http"` to the file's imports). In `waitTool`, between `waitBase` and `waitBounded`:

```go
	if c := mcpClientFrom(ctx); c.stateless && c.tasks {
		view, _, _, err := s.waitTaskStatus(ctx, p, t)
		if err != nil {
			return nil, err
		}
		return taskHandle(task28(view, "task", nil)), nil
	}
```

with `type taskHandle map[string]any` beside `inputRequired` in `mcpclient.go` ("a tool's answer that is a task handle, written as it is") and, in `writeTool`, beside the `inputRequired` branch: `if th, ok := out.(taskHandle); ok { s.mcpCounted(ctx, tool, "ok"); mcpwire.Write(w, id, map[string]any(th), nil); return }`.

In `mcpCall`, replace Task 8's `wait does not run as a task yet` stub with `if t.name == mcpwire.Wait { s.startWait(ctx, w, req.ID, p, c.Arguments, c.Task); return }`.

In `mcptasks.go`: add `wait *waitTask` to `taskRef`; in `decodeAnyTask`, a third branch `if t, ok := decodeWaitTask(id, p, now); ok { return taskRef{wait: &t}, true }`; in `tool()`, `if r.wait != nil { return mcpwire.Wait }`; in `statusOf`:

```go
	if r.wait != nil {
		view, res, _, err := s.waitTaskStatus(ctx, p, *r.wait)
		return view, res, err
	}
```

Replace the body of `tasksGet` after `taskParams` with:

```go
	if ref.wait != nil {
		view, res, cond, err := s.waitTaskStatus(ctx, p, *ref.wait)
		if err != nil {
			s.writeTaskError(ctx, w, req.ID, mcpwire.Wait, err)
			return
		}
		if readMCPClient(req.Params).stateless {
			if cond != "" {
				s.countWait(ctx, "task", cond) // 2026-07-28 has no tasks/result: the terminal poll is the end
			}
			mcpwire.Write(w, req.ID, task28(view, "complete", res), nil)
			return
		}
		mcpwire.Write(w, req.ID, view, nil)
		return
	}
```

before the existing `statusOf` lines, which stay for tail and run tasks. In `tasksResult`, in the `default:` branch, before writing: `if ref.wait != nil { if sc, ok := res["structuredContent"].(map[string]any); ok { s.countWait(ctx, "task", fmt.Sprint(sc["condition"])) } }` (`countWait` maps any unknown word to `settled`, so the label stays bounded). In `mcp`'s method `switch`, add:

```go
	case "tasks/cancel", "tasks/update":
		// Stateless: a wait holds nothing to stop or to feed. tasks/cancel stops the client's
		// following, and never the Maku task (D7); tasks/update has no outstanding request to answer.
		if _, ok := taskParams(w, req, p, s.now()); ok {
			mcpwire.Write(w, req.ID, map[string]any{"resultType": "complete"}, nil)
		}
```

Where slice 2 builds `server/discover`'s `capabilities`, add `"extensions": map[string]any{extTasks: map[string]any{}}` for a human principal. If slice 2's `Mcp-Name` check fails `tasks/get` (the test sends `Mcp-Name: <taskId>`), extend its name extraction: for the three `tasks/*` methods the name is `params.taskId`.

- [ ] **Step 4: Run to pass.** `go test ./internal/humanapi -run 'TestWait|TestDiscover|TestMCPTasks|TestRoomTail|TestRunCreate' -race -count=1`. Expected: `ok`; `mcptasks_test.go` passes unchanged.

- [ ] **Step 5: Commit.**

```bash
git add internal/humanapi/mcpwait.go internal/humanapi/mcpwait_test.go internal/humanapi/mcptasks.go internal/humanapi/mcp.go internal/humanapi/mcpclient.go
git commit -m "feat(humanapi): serve wait as a task on both MCP generations"
```

---

## Task 10: The list, the instructions, and the relay's own copies

**Files:**
- Modify: `internal/humanapi/mcp.go` (`mcpTools`, `mcpCall`'s `switch`, `mcpInstructions`), `internal/humanapi/mcp_test.go` (append)
- Modify: `internal/maku/localtools.go` (`withLocalTools`), `internal/maku/toollist_test.go` (append)

- [ ] **Step 1: Write the failing tests.** Append to `internal/humanapi/mcp_test.go`:

```go
// The developer's seven tools lead the list in one fixed order, on both generations; a sponsored
// principal's list has none of the four that act for a developer.
func TestMCPToolsListOrder(t *testing.T) {
	e := setup(t, mcpDirectOn, withSponsored(sponsoredP))
	names := func(out map[string]any) []string {
		b, _ := json.Marshal(out["result"])
		var r struct{ Tools []struct{ Name string } }
		_ = json.Unmarshal(b, &r)
		got := make([]string, len(r.Tools))
		for i, tool := range r.Tools {
			got[i] = tool.Name
		}
		return got
	}
	want := []string{"start", "wait", "answer", "cancel", "task", "inbox", "handoff"}
	_, old := rpc(t, e, viaMCP("dev"), "tools/list", nil)
	_, cur := rpc28(t, e, viaMCP("dev"), "tools/list", nil, noCaps)
	_, relay := rpc(t, e, viaRoomctl("dev"), "tools/list", nil)
	for name, got := range map[string][]string{"2025-11-25": names(old), "2026-07-28": names(cur), "maku's token": names(relay)} {
		if len(got) < len(want) || !slices.Equal(got[:len(want)], want) {
			t.Errorf("%s: %v, want %v first", name, got, want)
		}
	}
	_, app := rpc(t, e, bearer("slack-app"), "tools/list", nil)
	for _, n := range names(app) {
		if slices.Contains(want[:4], n) {
			t.Errorf("a sponsored principal lists %s", n)
		}
	}
	_, out := rpc(t, e, viaMCP("dev"), "initialize", map[string]any{"protocolVersion": "2025-11-25", "capabilities": map[string]any{}})
	if ins := fmt.Sprint(out["result"].(map[string]any)["instructions"]); !strings.Contains(ins, "git remote get-url origin") {
		t.Fatalf("the instructions do not say where repository comes from: %q", ins)
	}
}
```

(`slices` joins the imports; `bearer` and `sponsoredP` are `sponsored_test.go`'s.) If slice 2 pinned another order for `task`, `inbox`, `handoff`, this test replaces that expectation: the spec's table order is the contract. Append to `internal/maku/toollist_test.go`:

```go
// Until the relay becomes a pass-through, it serves its own start, wait, answer and cancel: a broker
// that lists them too does not replace the relay's entries, whose schemas its handlers read.
func TestRelayKeepsItsOwnFourTools(t *testing.T) {
	broker := `{"tools":[{"name":"start","description":"BROKER","inputSchema":{"type":"object","required":["id","repository"]}},` +
		`{"name":"wait","description":"BROKER","inputSchema":{"type":"object"}},{"name":"answer","description":"BROKER","inputSchema":{"type":"object"}},` +
		`{"name":"cancel","description":"BROKER","inputSchema":{"type":"object"}},{"name":"task","description":"t","inputSchema":{"type":"object"}},` +
		`{"name":"inbox","description":"i","inputSchema":{"type":"object"}},{"name":"handoff","description":"h","inputSchema":{"type":"object"}}]}`
	out, err := withLocalTools(json.RawMessage(broker), false)
	if err != nil {
		t.Fatal(err)
	}
	var list struct {
		Tools []struct{ Name, Description string }
	}
	if err := json.Unmarshal(out, &list); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range list.Tools {
		names = append(names, tool.Name)
		if tool.Description == "BROKER" {
			t.Errorf("%s is the broker's entry: the relay's handler would refuse its arguments", tool.Name)
		}
	}
	if !slices.Equal(names, sixTools) {
		t.Fatalf("%v, want %v", names, sixTools)
	}
}
```

- [ ] **Step 2: Run and see them fail.**

```bash
go test ./internal/humanapi -run TestMCPToolsListOrder -race -count=1; go test ./internal/maku -run TestRelayKeepsItsOwnFourTools -race -count=1
```

Expected: the first fails on the order (`handoff` first, no `start`); the second on `start is the broker's entry`.

- [ ] **Step 3: Implement.** In `mcpTools`, replace the head of `all`:

```go
	all := []mcpTool{
		// The developer's loop first, in the order every client lists it (the spec's tool table).
		s.startToolEntry(), s.waitToolEntry(), s.answerToolEntry(), s.cancelToolEntry(),
		s.taskToolEntry(), s.inboxToolEntry(), s.handoffToolEntry(),
```

followed by the `rooms_list`, `room_tail` and `room_fork` entries as they are. The sponsored list is built from `sponsoredTools` by name, so it is unchanged. Remove the four `case c.Name == mcpwire.… && !p.Sponsored:` lines Tasks 4, 5, 6 and 8 added to `mcpCall`'s `switch`: the list now finds them (`i >= 0`). In `mcpInstructions`, append to the string: `" Pass repository (owner/name, read from \`git remote get-url origin\`) to \`" + mcpwire.Handoff + "\` and \`" + mcpwire.Start + "\`."`. If slice 2 moved the instructions to an embedded file, add the sentence there.

In `internal/maku/localtools.go`, add below `sixTools`:

```go
// relayOwned are the tools maku mcp still serves itself. The broker lists its own since the direct
// connection; until the relay is a pass-through, the relay's entry wins, since its handler reads
// its own arguments.
var relayOwned = map[string]bool{mcpwire.Start: true, mcpwire.Wait: true, mcpwire.Answer: true, mcpwire.Cancel: true}
```

and in `withLocalTools`, directly after `tools, _ := list["tools"].([]any)`:

```go
	tools = slices.DeleteFunc(tools, func(t any) bool {
		tool, _ := t.(map[string]any)
		return relayOwned[fmt.Sprint(tool["name"])]
	})
```

- [ ] **Step 4: Run to pass.**

```bash
go test ./internal/humanapi ./internal/maku ./internal/mcpwire -race -count=1
```

Expected: `ok`. `TestEveryToolSchemaNodeNamesItsType` (`mcpschema_test.go`) now walks the four new schemas: every node with `properties`, `enum`, `items` or `pattern` names its `type`. `internal/maku`'s existing list tests (`toollist_test.go`, `legacymcp_test.go`) pass unchanged.

- [ ] **Step 5: Commit.**

```bash
git add internal/humanapi/mcp.go internal/humanapi/mcp_test.go internal/maku/localtools.go internal/maku/toollist_test.go
git commit -m "feat(humanapi): list the developer loop first on /mcp"
```

---

## Task 11: Docs, the acceptance runbook, the gate

**Files:**
- Modify: `website/content/docs/reference/api.md` (`` ### `POST /mcp` `` at `:852`), `website/content/docs/use/cli.md` (`## The MCP server` at `:195`), `website/content/docs/guide/terminal-and-coding-agent.md` (`## Six tools and \`/maku\`` at `:23`, `## Follow and come back` at `:50`)
- Create: a runbook beside the existing ones (`ls website/content/docs/operate/runbooks/ 2>/dev/null || grep -rln 'runbook' website/content/docs/operate | head`), named `direct-mcp-acceptance.md` in that directory, with the front matter its neighbours use

- [ ] **Step 1: Write the pages.**

| Page | Add |
|---|---|
| `reference/api.md` | The tool table in list order, with each tool's arguments (`start`: `id`, `repository` required, `workflow`). How `wait` answers, as the spec's "Waiting" table, with the three shapes' JSON (`resultType: "task"`, `{task: …}`, the bounded result and its `next`). How a question arrives, as the "Planner questions" table, with one `input_required` example and its retry. That `tasks/cancel` stops following and never cancels the task. The call bounds: 25 s, and 55 s for `wait` on the direct path. The two counters and their labels. |
| `use/cli.md` | Under "The MCP server": the seven tools come from the broker; `maku mcp` still serves its own four for clients that connect through it. Where an answer's source shows on the room page. |
| `guide/terminal-and-coding-agent.md` | One paragraph: with a client that shows forms, a question is a form; otherwise the agent asks you and relays your answer, and the room says so. A mermaid sequence of hand-off → form → wait → question → result. |
| the runbook | Acceptance on the local k3d factory, as the spec's "Testing and acceptance" asks: with no `maku` on `PATH` (`command -v maku` prints nothing), first Claude Code, then OpenCode: add the server (slice 3's commands), sign in, hand off a small task, answer one question, follow to the result. For each client a table of what to observe: Claude Code, `wait` returns a task handle and the question is a form (the room's timeline says "in a form"); OpenCode, `wait` returns within 50 s with `call wait again` and the question is text (the timeline says "relayed"); for both, an approval appears as a link only. The commands that read the evidence: `kubectl … port-forward` to `:9090` and `curl -s localhost:9090/metrics | grep -E 'maku_mcp_(waits|questions)_total'`. |

No design id, no cluster name, no status word; the runbook says "the local k3d factory", as the spec does.

- [ ] **Step 2: Check and commit.**

```bash
task docs && task names
git add website/content/docs && git commit -m "docs: document the developer loop on the direct MCP connection"
```

- [ ] **Step 3: Run the gate.**

```bash
task check
```

Expected: exit 0. Never claim the slice done without its output.

- [ ] **Step 4: Run the runbook** on the local k3d factory with a human at the browser, and paste each observation table, filled, into the pull request. A client that fails a row is a finding for the spec's owner, not a reason to change a decision here.

---

## Self-review

| Spec requirement | Task |
|---|---|
| The broker serves `start`, `wait`, `answer`, `cancel`; fixed list order on both generations | 4, 5, 6, 8, 10 |
| `start`: `repository` required; the instructions name `git remote get-url origin` | 6, 10 |
| No tool approves; `wait` returns an approval as a link; URL mode where declared | 8 (deviation 2) |
| `wait`: 2026-07-28 task, `tasks/get`, `tasks/cancel` stops following only | 9 |
| `wait`: the existing 2025-11-25 shape | 9 |
| `wait`: neither, within 50 s, with a next step to call again | 7, 8 |
| Stateless task id, either replica, every request authorized as the caller | 8 (`decodeWaitTask`, `waitRows` as `p`), 9 |
| Question as `input_required` with a form, retried with `inputResponses`; tool text otherwise | 1, 5 |
| A form unanswered for 60 s is abandoned; the next call is text | 1, 5 (deviation 3) |
| The answer's room event carries `source: form | relayed | web | slack`; the room UI shows it | 2, 3 (deviation 6) |
| `maku_mcp_waits_total`, `maku_mcp_questions_total` | 5, 8, 9 |
| The broker's per-call timeout is the only one on the bypass, and is tested | 7 |
| The relay's copies are not deleted here | 10 (`relayOwned`); slice 6 deletes them |

Names used across tasks: `mcpClient`, `readMCPClient`, `mcpClientFrom`, `inputRequired`, `taskHandle`, `formRequest`, `urlRequest`, `formAnswer`, `formBool`, `formString`, `formAction`, `offerForm`, `settleForm`, `formKey`, `formConfirm`, `formAnswerKey` (1, 4, 5); `ViaMCPForm`, `Source*`, `RecordAnswer` (2); `mcpActVia`, `countQuestion` (5); `handoffStartIn`, `startRefusal`, `startHandoff` (6); `mcpTimeoutFor`, `waitBound` (7); `waitMark`, `waitTask`, `waitBase`, `waitBounded`, `waitDone`, `waitTimeout`, `countWait`, `stepClock` (8); `waitTaskStatus`, `startWait`, `task28` (9).
