# Direct MCP connection (no `maku` binary): design

**Date:** 2026-12-03 · **Status:** design, decided by the owner in a grilling session (Q1–Q15, 2026-12-03) · **Builds on:** [ADR 0059, the factory from your coding agent](../../../website/content/docs/decisions/0059-factory-from-your-coding-agent.md) · **Scope:** `internal/mcpwire`, `internal/humanapi` (`mcp*.go`, `server.go`), `internal/mcp` (metrics and spans only), `internal/authn`, `internal/maku` (`mcp.go`, `localtools.go`, `setup.go`, `skill/`), `charts/maku` and `charts/agent-factory` (route and identity client), `website/content/docs`. **Not here:** see [Not in this spec](#not-in-this-spec).

## Conclusion

Today a developer must install the `maku` binary to use the factory from a coding agent: the broker's `/mcp` refuses every token that is not `maku`'s own (`403 mcp_needs_maku`), and the tools a developer actually uses (`start`, `wait`, `answer`, `cancel`) exist only inside the `maku mcp` stdio relay.

This design makes the broker a standard remote MCP server. A coding agent on the developer's machine is given the broker's URL and one client ID, signs in through the browser, and gets the whole default tool surface from the broker. The relay stays as a thin pass-through for clients that cannot connect directly.

```mermaid
flowchart LR
  subgraph laptop["Developer machine"]
    CC["Claude Code<br/>(tasks, forms, skills)"]
    OC["OpenCode<br/>(forms or text, no tasks)"]
    OLD["Other clients"] --> RELAY["maku mcp<br/>thin pass-through"]
  end
  subgraph cluster["Cluster, private hostname"]
    RT{{"HTTPRoute"}}
    O2P["oauth2-proxy"]
    BRK["maku-broker<br/>POST /mcp<br/>GET /.well-known/oauth-protected-resource"]
    UI["Web UI and API"]
    IDP["Identity provider<br/>public client maku-mcp, PKCE"]
  end
  CC & OC & RELAY -- "/mcp, bearer" --> RT
  RT -- "/mcp and metadata: direct" --> BRK
  RT -- "everything else" --> O2P --> UI
  CC & OC -. "browser sign-in" .-> IDP
  BRK -. "JWKS" .-> IDP
```

## Why

| Today | Consequence | With this design |
|---|---|---|
| `/mcp` accepts only `maku`'s client ID | Every developer installs a binary and runs `maku setup` and `maku login` before a first hand-off | Add a URL and a client ID to the coding agent; sign in in the browser |
| `start`, `wait`, `answer`, `cancel` live in the relay | Two implementations of the developer loop (relay and broker) | One implementation, on the broker |
| Every call passes oauth2-proxy (30 s cap) | Calls are held to 25 s; the relay polls `tasks/get` itself | `/mcp` bypasses the proxy; waits are native tasks or bounded waits |
| `/mcp` speaks 2025-06-18 and 2025-11-25 only | A 2026-07-28 client is refused with 400 and must fall back | Both generations are served |
| The hand-off skill is written to disk by `maku setup` | A client that skipped setup has no guidance, and an installed skill can lag the broker | Server `instructions` and prompts for all; the skill over MCP where supported |
| Neither MCP server emits spans; run tool calls on `:8090` have no metric | MCP traffic cannot be measured or traced | Metrics and spans on both servers, first slice |

## Owner decisions (2026-12-03)

| # | Decision |
|---|---|
| D1 | This is its own spec in Maku. The agentgateway upgrade and the dashboard review are separate designs in ai-native-ref. |
| D2 | The headline goal is zero-install direct connection. |
| D3 | The first version serves coding agents on the developer's machine, on the private hostname. No public exposure, no hosted clients, no machine clients. |
| D4 | The broker serves the whole default tool surface. The repository is a tool argument; checkout is the agent's own git. |
| D5 | No approval of a merge, a push or a spend over MCP. Approvals stay in the web UI and Slack; an MCP client only ever receives a link. |
| D6 | Sign-in uses one pre-registered public client (`maku-mcp`, authorization code with PKCE). The broker publishes OAuth protected-resource metadata. |
| D7 | `wait` is a native MCP task when the client declares tasks, otherwise a bounded wait that returns within 50 s. |
| D8 | A planner question is an `input_required` form when the client declares elicitation, otherwise tool text. The room records how each answer arrived. |
| D9 | Guidance is the server `instructions` plus the three prompts for every client, and the skill over MCP for clients that declare the extension. |
| D10 | The wire layer stays hand-written, serves 2025-11-25 and 2026-07-28, and is gated by the official MCP conformance suite in CI. |
| D11 | `/mcp` and its metadata path bypass oauth2-proxy. The web UI stays behind it. |
| D12 | The relay becomes a thin pass-through. Its copies of `start`, `wait`, `answer` and `cancel` are deleted. Tools that need the local filesystem stay local. |
| D13 | The first slice instruments both MCP servers. `:8090`'s behaviour is otherwise unchanged. |
| D14 | Off by default. Done when Claude Code and OpenCode each complete the full loop on the local k3d factory. |

## Facts this design rests on

Checked 2026-12-03. Sources are in [References](#references).

- **Clients.** Claude Code supports 2026-07-28, the tasks extension, form and URL elicitation, and skills over MCP (beta). OpenCode supports 2026-07-28 and elicitation, not tasks; it can declare forms without rendering them. Cursor and VS Code Copilot have no tasks. Codex CLI and Gemini CLI support is unconfirmed. Codex cuts a tool call after 60 s by default.
- **Go SDKs.** Neither `modelcontextprotocol/go-sdk` v1.9.0 nor `mark3labs/mcp-go` v1.7.0 implements the 2026-07-28 tasks extension; skills are unreleased. Maku's layer is hand-written (`internal/mcpwire`), so nothing is lost by staying so.
- **Identity provider.** ZITADEL has no Client ID Metadata Documents (open pull requests) and Dynamic Client Registration is not confirmed in a release. A pre-registered client works on any OIDC provider.
- **Spec calendar.** The next revision is 2027-03-30; tasks are expected to return to the core. The conformance gate (D10) is what tells us when that breaks us.

### Spike before slice 3

Three facts could not be confirmed from documentation. Slice 3 starts with a spike that answers them, on a laptop, and records the answers in this file:

1. Do Claude Code and OpenCode accept a pre-registered client ID for a remote HTTP server, and what is the exact command for each?
2. Which tasks shape does Claude Code speak to a server that offers both: the 2025-11-25 one Maku has (`tasks/result`) or the 2026-07-28 extension (`resultType: "task"`, `tasks/get`, `tasks/update`)?
3. On the bypassed path, can any forwarded identity header (`X-Forwarded-User`, `X-Auth-Request-*`) reach a handler that trusts it?

If (1) is "no" for a client, that client stays on the relay and the spec is unchanged. If (3) is "yes", slice 3 strips or refuses those headers on `/mcp` before anything else ships.

#### Spike results (2026-12-07)

| # | Question | Answer |
|---|---|---|
| 1a | Claude Code, pre-registered client | **Yes.** `claude mcp add --transport http --client-id 402896515170829688 --callback-port 8976 maku-spike http://127.0.0.1:8765/mcp`, then `claude mcp login maku-spike`; `claude mcp list` reported connected. The callback port was fixed at 8976 and both loopback forms were registered; the issuer-observed form was not logged. The JWT's `iss` was the configured issuer, `client_id` was the spike client, and `aud` contained both that client and the project; the token had no `scope` claim. Version 2.1.337. |
| 1b | OpenCode, pre-registered client | **Yes.** The `mcp.servers.maku-spike` remote entry used `oauth: {client_id: "402896515170829688", scope: "openid profile email offline_access urn:zitadel:iam:org:project:id:388252679236747629:aud", callback_port: 8976, redirect_uri: "http://127.0.0.1:8976/callback"}`; `opencode mcp auth maku-spike` then `opencode mcp list` reported connected. Its JWT had the same issuer, `client_id` and audience properties, and no `scope` claim. Version 2.3.2. |
| 2 | Tasks shape Claude Code speaks to a server offering both | **Connection shape measured; tool-call shape not measured.** Claude Code sent 2026-07-28 `server/discover` and `tools/list`, declaring form and URL elicitation but no tasks extension. OpenCode sent 2025-11-25 `initialize` and `tools/list`, declaring form and URL elicitation and roots, but no tasks. Neither model-backed `tools/call` probe ran: Claude's isolated configuration had no model login, and OpenCode's model provider refused the request for insufficient credits. No task parameter or tasks extension is inferred from these results. |
| 3 | Forwarded identity header reaching a trusting handler | The code audit found only `ForwardedAccessHeader` (`X-Forwarded-Access-Token`), read by `internal/authn/humans.go`; no production handler reads the other forwarded identity headers. The authenticated live-header matrix was not run. Slice 3 strips all ten headers on `/mcp` either way. |

## Architecture and contracts

### Protocol generations (D10)

`/mcp` stays one `POST` endpoint, one JSON-RPC message per request, no session, no GET stream.

| Generation | How it is recognised | Behaviour |
|---|---|---|
| 2025-06-18, 2025-11-25 | `initialize`, then `MCP-Protocol-Version` header | As today |
| 2026-07-28 | `_meta["io.modelcontextprotocol/protocolVersion"]` on the request, with `Mcp-Method` and `Mcp-Name` headers | No `initialize`. `server/discover` answers versions, capabilities and server identity. Every result carries `resultType`. List results carry `ttlMs` and `cacheScope: "private"`. |

- `Mcp-Method` or `Mcp-Name` disagreeing with the body is refused with `HeaderMismatch` (-32020). An unsupported version is `UnsupportedProtocolVersion` (-32022) with the supported list.
- `tools/list` is returned in one fixed order (the order of the table below), on both generations.
- The generation is decided per request in `internal/mcpwire`, so `internal/mcp` (`:8090`) can reuse it later without change.
- **Conformance gate:** the official suite runs against a broker started by the test, for both generations, as a required CI step.

### Tool surface (D4, D5)

| Tool | Purpose | Notes |
|---|---|---|
| `start` | Hand a piece of work to the factory | `repository` (`owner/name`) is required; the instructions tell the agent to read it from `git remote get-url origin` |
| `wait` | Follow a task to its next state that needs the developer, or to its end | Task or bounded wait (D7) |
| `answer` | Answer the planner's open question | Form or text (D8) |
| `cancel` | Cancel one of the caller's own tasks | |
| `task` | Where one task stands | Existing |
| `inbox` | What needs the caller | Existing |
| `handoff` | The planner loop | Existing |

- No tool approves a merge, a push or a spend. `wait`, `task` and `inbox` return an approval as a link to the web UI. Where the client declares URL-mode elicitation, the link is offered that way.
- **Enforcement of D5:** approval routes refuse a token whose `client_id` is the `maku-mcp` client, with `403 mcp_no_approval`, counted in `maku_rooms_rejected_actions_total{reason="mcp_no_approval"}`. A test calls every approval route with such a token.
- The relay-only tools that read the local filesystem (`room_checkout`, `coordination_checkout`, and the planned `policy_check`) stay in the relay and the CLI.

### Sign-in (D6, D11)

- `GET /.well-known/oauth-protected-resource` (and the path-suffixed form for `/mcp`) answers the resource identifier, the authorization server (the configured issuer) and the scopes. No authentication.
- An unauthenticated or invalid `POST /mcp` answers `401` with `WWW-Authenticate: Bearer resource_metadata="…"`.
- The broker accepts a bearer on `/mcp` when its `client_id` is either `maku`'s client (the relay) or the `maku-mcp` client. The web client's tokens are still refused: the reason P18 gives in `mcp.go` (nothing on `/mcp` carries the web UI's standing) is unchanged.
- Group membership and the active GitHub user check apply as today.
- The operator creates the `maku-mcp` public client at the identity provider (authorization code with PKCE, loopback redirect URIs on any port, JWT access tokens), as for the web and CLI clients: no chart here creates identity clients. The chart carries its ID (`broker.oidc.keys.mcp`) and adds a second route rule that sends `/mcp` and the metadata path straight to the broker.
- The setting requires access tokens (`tokenUse: access`): an MCP client never presents an ID token, so a configuration that validates ID tokens is refused at load.
- The web UI shows, per coding agent, the one command that adds the server.

### Waiting (D7)

| Client declares | `wait` returns |
|---|---|
| 2026-07-28 tasks extension | `resultType: "task"`; the client polls `tasks/get`; `tasks/cancel` stops following (it does not cancel the Maku task) |
| 2025-11-25 tasks | The existing task shape (`mcptasks.go`) |
| Neither | Within 50 s: the state, and a next step that says to call `wait` again |

The task ID stays stateless (it carries the query), so either replica answers and a client can resume after a restart. Every task request is authorized against the caller, as today.

### Planner questions (D8)

| Client declares | The question arrives as | Recorded source |
|---|---|---|
| Elicitation, 2026-07-28 | `resultType: "input_required"` with a form; the client retries with `inputResponses` | `form` |
| Elicitation, 2025-11-25 | Not available without a stream: tool text | `relayed` |
| Nothing | Tool text that tells the agent to ask its user and call `answer` | `relayed` |

- A form with no response within 60 s (OpenCode's unrendered form) is abandoned; the next call returns the question as text.
- The room event for the answer carries `source: form | relayed | web | slack`, and the room UI shows it.

### Guidance (D9)

- `instructions` is served on `initialize` and on `server/discover`, generated from the same embedded text as today.
- The three prompts (`handoff`, `task`, `inbox`) are unchanged.
- **Skills over MCP:** when the client declares `io.modelcontextprotocol/skills`, the broker serves `skills/list`, `skills/get` and `resources/read` for `skill://maku-handoff/SKILL.md`, with a sha256 and size per file. The content is the file embedded in the binary (`internal/maku/skill`), which stays the single source.

Checked 2026-12-18 (slice 5):

- **Q1 (settings object / `revision`):** no `revision` field was added; the settings object still has only the optional `directoryRead` boolean (default `false`), so `{}` is unchanged ([specification/beta/skills.mdx](https://github.com/modelcontextprotocol/ext-skills/blob/main/specification/beta/skills.mdx), [docs/decisions.md](https://github.com/modelcontextprotocol/ext-skills/blob/main/docs/decisions.md)).
- **Q2 (Claude Code client capability declaration):** Claude Code (v2.1.331+) requires `2026-07-28` and discovers skills from `server/discover` declaring `resources: {}` and `extensions["io.modelcontextprotocol/skills"]: {}` ([code.claude.com/docs/en/mcp](https://code.claude.com/docs/en/mcp), [modelcontextprotocol.io/extensions/client-matrix](https://modelcontextprotocol.io/extensions/client-matrix)).
- **Q3 (`resources/list` and `resources/templates/list`):** the broker serves both alongside `resources/read`, so any client or conformance check that enumerates declared `resources` succeeds ([specification/beta/skills.mdx](https://github.com/modelcontextprotocol/ext-skills/blob/main/specification/beta/skills.mdx)).
- **Q4 (Claude Code enablement):** enabled by default on Pro, Max and Ultra plans in Claude Code v2.1.331+; Team and Enterprise plans require org admin activation, and `Skill(mcp__<server>__*)` permission rules can gate loading ([code.claude.com/docs/en/mcp](https://code.claude.com/docs/en/mcp)).

### The relay (D12)

- `maku mcp` forwards every message to `/mcp` with the developer's token and adds only the local filesystem tools.
- `maku setup` configures the direct connection for a client the [spike](#spike-before-slice-3) proves, and the relay otherwise.
- Removed with the local tool copies: the relay's `tasks/result` polling, its elicitation timeout handling and the `roots/list` wait (roots are deprecated in 2026-07-28).

Checked 2026-12-18 (slice 6):

- **B1 (broker tools & order):** `start`, `wait`, `answer`, `cancel`, `task`, `inbox`, `handoff` are served on `/mcp` in fixed order (`internal/humanapi/mcp.go`, `mcpstart.go`, `mcpwait.go`, `mcpanswer.go`, `mcpcancel.go`); `TestHumanToolList` passes.
- **B2 (task reference resolution):** broker tools (`tasktool.go`, `mcpwait.go`, `mcpanswer.go`, `mcpcancel.go`) only accepted `envelope.ValidID` after slice 4; resolved in slice 6 by adding broker-side reference resolution (`internal/humanapi/mcpref.go`) before deleting the relay's `resolveCall`.
- **B3 (`handoff` next step):** `internal/humanapi/handoff.go` returns `blockResult` with `agent` guidance ("Ask the developer this one question..." / "Call start with this id now.").
- **B4 (`repository` argument):** `internal/humanapi/handoff.go` takes `repository`, auto-selects when one repo is served, and asks/refuses when multiple repos are served; `mcpprompts.go` and `SKILL.md` are updated together in slice 6 to pass `repository` from `git remote get-url origin`.
- **B5 (form and text confirmation paths):** `Test*Form*`, `Test*InputRequired*`, `Test*Elicit*` pass in `internal/humanapi`.
- **B6 (no `x-mcp-header`):** none in `internal/humanapi` or `internal/mcpwire`.
- **B7 (`tasks/result` on working task):** `internal/humanapi/mcptasks.go` (`tasksResult`) returns `-32600 task_working: poll tasks/get until it completes`, never blocking.
- **B8 (broker setup answer):** `internal/humanapi/rooms.go` (`writeSetup`) already carries `mcpURL` and `mcpClientID`, omitted when direct MCP is off.
- **B9 (spike commands):** Claude Code uses `claude mcp add --transport http --scope user --client-id <id> --callback-port 8976 maku <url>` (plus `claude mcp login maku`); OpenCode uses a remote `mcp.servers.maku` entry with `oauth: {client_id, callback_port, redirect_uri}` and `opencode mcp auth maku` (no CLI add command for remote, so `maku setup opencode` keeps the relay).
- **B10 (k3d identity leg):** `task chart:identity:k3d` runs `charts/agent-factory/tests/identity.sh` (stub OIDC issuer; live acceptance also needs `human.mcp.direct.enabled: true`, the `maku-mcp` public client, and a served repository with planner enabled).
- **B11 (metrics):** `maku_mcp_calls_total`, `maku_mcp_call_duration_seconds`, `maku_mcp_waits_total`, `maku_mcp_questions_total` exist in `internal/metrics/metrics.go`.
- **B12 (skills over MCP):** `TestSkills` passes in `internal/humanapi`; Claude Code v2.1.331+ enables skills over MCP by default on Pro/Max/Ultra plans (org admin activation on Team/Enterprise).

| Tool | Where it runs | Needs the developer's disk | Verdict |
|---|---|---|---|
| `room_tail` | broker | no | Pass through |
| `room_fork` | broker | no | Pass through |
| `coordination_plan` | broker | no | Pass through |
| `room_checkout` | relay | yes | Keep, local (no form; refuses flagged files with terminal command) |
| `coordination_checkout` | relay | yes | Keep, local (no form; refuses flagged files with terminal command) |
| `coordination_open` | relay | no (human token) | Keep for now until `coordination_draft` serves humans on the broker |

### Observability (D13)

Both servers, `/mcp` and `:8090`:

| Signal | Shape |
|---|---|
| `maku_mcp_calls_total` | `server` (`human`, `run`), `tool`, `outcome` (`ok`, `tool_error`, `refused`, `protocol_error`), `client`, `generation` |
| `maku_mcp_call_duration_seconds` | Histogram; `server`, `tool`, `outcome` |
| `maku_mcp_waits_total` | `mode` (`task`, `bounded`), `outcome` (`settled`, `needs_you`, `timeout`) |
| `maku_mcp_questions_total` | `mode` (`form`, `text`), `outcome` (`answered`, `abandoned`) |
| Span `mcp <method> <tool>` | Continues `traceparent` from `_meta`, else from the HTTP header; attributes for tool, outcome, client, generation, room |

- `client` is the `clientInfo.name` mapped to a fixed allow-list (`claude-code`, `opencode`, `codex`, `gemini-cli`, `cursor`, `copilot`, `maku`, `other`), so a client cannot mint label values.
- `maku_rooms_human_mcp_calls_total` keeps being emitted for one minor release, then is removed; the dashboards move in the ai-native-ref observability design.

## Security invariants

- No approval over MCP (D5), enforced on the routes, not in the tool list.
- `/mcp` trusts the bearer only. No forwarded identity header is read on the bypassed path; a test sends each one and expects no effect.
- The web client's token never drives `/mcp`.
- The audience check is exact and single, as today; a token for another resource is refused.
- A room message, an issue body or a tool result never changes what a tool is allowed to do: authority comes from the token and the caller's access, nothing else.
- Rate limits stay per principal. The bypass removes the proxy's cap, so the broker's own per-call timeout becomes the only one and is tested.

## Slices

Each slice is one implementation plan, built and merged in order. Each leaves the product working.

| # | Slice | Proves |
|---|---|---|
| 1 | Metrics and spans on `/mcp` and `:8090` | Per-tool calls, latency and traces exist before behaviour changes |
| 2 | 2026-07-28 on `/mcp`, deterministic lists, conformance gate | Both generations pass the official suite |
| 3 | Spike, then sign-in: identity client, protected-resource metadata, `401` challenge, approval refusal, route bypass | Claude Code signs in and lists tools with no `maku` binary |
| 4 | `start`, `wait`, `answer`, `cancel` on the broker, with the task and form paths and their fallbacks | The full loop from Claude Code and from OpenCode |
| 5 | Skill over MCP | Claude Code loads `maku-handoff` from the broker |
| 6 | Thin relay, `maku setup` defaults to direct, docs | One implementation of each tool remains |

## Testing and acceptance

- Unit and wire tests per slice, in the style of `mcp_test.go` and `mcptasks_test.go`: one table per generation.
- The conformance suite, required in CI from slice 2.
- **Acceptance (D14)**, on the local k3d factory, recorded in a runbook: with no `maku` binary on PATH, Claude Code and then OpenCode each add the server, sign in, hand off a small task, answer one planner question, and follow the task to its result. Claude Code must use the task and form paths; OpenCode the bounded-wait path.
- The setting `human.mcp.direct.enabled` defaults to `false`. Off, the metadata path answers 404 and `/mcp` behaves as today.

## Not in this spec

- A public `/mcp` endpoint, hosted clients (claude.ai, ChatGPT), machine clients with client credentials.
- The broker acting as an OAuth authorization server, Dynamic Client Registration, Client ID Metadata Documents. Revisit when the identity provider ships one of them.
- Enterprise-managed authorization and cross-app access.
- MCP Apps (no command-line client renders them), Events (one client supports them), Server Cards, file uploads.
- Moving `:8090` and the harness clients to 2026-07-28.
- Adopting an MCP SDK.
- Dashboards and alerts for the new metrics: the ai-native-ref observability design.

## References

- [MCP 2026-07-28 changelog](https://modelcontextprotocol.io/specification/2026-07-28/changelog)
- [Extension support by client](https://modelcontextprotocol.io/extensions/client-matrix)
- [Tasks extension, SEP-2663](https://modelcontextprotocol.io/seps/2663-tasks-extension)
- [Skills over MCP](https://modelcontextprotocol.io/extensions/skills/overview)
- [Client registration in 2026-07-28](https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization/client-registration)
- [go-sdk releases](https://github.com/modelcontextprotocol/go-sdk/releases), [go-sdk tasks issue 1559](https://github.com/modelcontextprotocol/go-sdk/issues/1559)
- [A more predictable release cycle for MCP](https://blog.modelcontextprotocol.io/posts/mcp-release-cycle/)
- [ZITADEL Client ID Metadata Documents pull request](https://github.com/zitadel/zitadel/pull/12860)
