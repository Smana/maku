# The coding-agent experience: a study

**Date:** 2026-12-16. **Read at:** `ffd02aeb` (maku), `a7e972cb` (`feat/direct-mcp-slice4`, unpushed),
`3cf6869` (`openai/codex`). **Produces:** four specs and their plans:

| Track | Spec | Plan |
|---|---|---|
| 1. Stay connected | [`2026-12-16-agent-stay-connected-design.md`](../specs/2026-12-16-agent-stay-connected-design.md) | [`2026-12-16-agent-stay-connected-plan.md`](../plans/2026-12-16-agent-stay-connected-plan.md) |
| 2. Speak human | [`2026-12-16-agent-speak-human-design.md`](../specs/2026-12-16-agent-speak-human-design.md) | written after direct-MCP slice 4 merges |
| 3. Codex first-class | [`2026-12-16-codex-first-class-design.md`](../specs/2026-12-16-codex-first-class-design.md) | written with track 2's plan |
| 4. Client-neutral skill | [`2026-12-16-client-neutral-skill-design.md`](../specs/2026-12-16-client-neutral-skill-design.md) | [`2026-12-16-client-neutral-skill-plan.md`](../plans/2026-12-16-client-neutral-skill-plan.md) |

## Conclusion first

A developer's coding agent is one of Maku's main doors. The loop works in Claude Code and OpenCode,
but it is not yet pleasant, and in Codex it is unproven:

- **An expired login removes Maku from the agent.** The relay forwards the handshake with the token;
  a refused token becomes a protocol error and the client drops the server. The message says to
  run `maku login` "with no restart", which cannot hold. This study's own session hit it.
- **The developer reads machine output.** Three of seven everyday tools answer with JSON printed as
  text, one with a space-padded card; refusals carry codes, config keys and the identity provider's
  name; results say "room" while arguments say "task". The skill tells the agent to show all of it
  "as it is".
- **Long calls are silent.** Planning (up to 25 s), the start form (up to 5 min) and the wait for the
  task to appear (up to 60 s) send nothing.
- **Clients without forms dead-end.** `start` hands back a `gh` command that files and does not
  start; `answer` says "nothing was written" and stops.
- **Codex is registered, never measured.** It gets the same server and skill, with no timeout, no
  annotations (so it asks before every read), a doctor that never finds its record, and docs that
  promise a `/maku` it does not have.
- **The skill is written for Claude Code** and has no words for sign-in, waiting, a task needing the
  developer, or a finished task.

The four tracks fix these in order: slice 4 of the direct-MCP work first, then Speak human; Stay
connected in parallel; Codex and the skill last.

```mermaid
flowchart LR
  S4[direct-MCP slice 4] --> T2[2 Speak human]
  T1[1 Stay connected]
  T2 --> T3[3 Codex first-class]
  T2 --> T4[4 Client-neutral skill]
  T1 --> T3
```

## The bar

Settled first (Q1), and every decision below serves it: **after one `maku setup`, a developer hands
work off, answers Maku's question, starts the work, follows it and gets the pull request without
leaving their coding agent, an expired login included.** Only approvals send them to the task page,
as already decided (ADR 0059 FA7, direct-MCP D5).

## Method

Three passes, then a grilling with the owner.

| Pass | Read |
|---|---|
| The surface | `internal/maku` (setup, relay, local tools, doctor, auth), `internal/maku/skill`, the humans' MCP server in `internal/humanapi`, `internal/mcpwire`, the repository's agent folders |
| Prior work | the direct-MCP spec and its six slice plans, ADR 0059 and 0060, the spec-intake, steer and finish-line specs, the two competitor reports, the reader pages on interfaces, the CLI and status |
| The clients | current docs for Codex, Claude Code, Cursor, OpenCode and Gemini CLI; the MCP specification; `openai/codex` source at `3cf6869` for what its docs do not say |

## Observed

On 2026-12-16 the Claude Code session that ran this study started with the `maku` server failed:
`not_logged_in: run maku login in a terminal maku mcp reads the new token on the next call, with no
restart`. The same machine had both skill generations installed (`maku-handoff` and the pre-rename
`factory-handoff` v0.44.0) in `~/.claude/skills` and `~/.agents/skills`, and both `/maku` and
`/factory` commands in `~/.claude/commands` and `~/.config/opencode/commands`. The old skill names
tools that no longer exist. The repository holds an untracked `.cursor/skills/factory-handoff/SKILL.md`
in the same state.

## Findings

### What each client gets today

| Client | Registration | Skill | `/maku` | Extras | Tested |
|---|---|---|---|---|---|
| Claude Code | `claude mcp add --scope user maku -- maku mcp` | `~/.claude/skills` | yes | none | acceptance client |
| OpenCode | `opencode mcp add --global …` | `~/.agents/skills` | yes | `codemode: false`, 900 s timeout, service restart, forms warning | acceptance client |
| Codex | `codex mcp add maku -- maku mcp`; project: a printed snippet | `~/.agents/skills` | no | none | never |
| Gemini | `gemini mcp add --scope user …` | `~/.gemini/skills` | no | trusted-folder note | never |
| Cursor, Copilot | a printed snippet | own folders | no | none | never |

Source: `internal/maku/setup.go:73-113`. No instructions file (`AGENTS.md`, `CLAUDE.md`) is written
for any client.

### The humans' MCP tools

| Tool | Served by | Result | Agent hint |
|---|---|---|---|
| `handoff` | broker; the relay rewrites its description and appends `next:` | Markdown plan | yes, mixed into shown text |
| `start` | relay (broker after slice 4) | JSON as text | inside the JSON |
| `inbox` | broker | Markdown table "Factory rooms" | no |
| `task` | broker | padded card | no |
| `wait` | relay (broker after slice 4) | card, or table + "nothing new yet" | no |
| `answer` | relay (broker after slice 4) | JSON as text | sometimes, addressed to the human |
| `cancel` | relay (broker after slice 4) | JSON as text | no |

Protocol features: server instructions (six sentences), three prompts, `structuredContent`
everywhere, `outputSchema` on three tools, form elicitation for start, answer, cancel and checkout,
URL elicitation for the approval link only, progress for `wait` only, roots, cancellation, tasks
for two advanced tools. None: tool titles or annotations, resources, logging, completions,
`listChanged`.

### Friction, by kind

| Kind | Finding | Where | Track |
|---|---|---|---|
| Connection | expired login fails the handshake; the server is dropped | `internal/maku/mcp.go:212`, `:295-306` | 1 |
| Connection | no sign-in from inside the agent; `Login` prints to a terminal | `internal/maku/auth.go:79-102` | 1 |
| Connection | `mcp: 502: Bad Gateway`, `mcp_off: … human.mcp.enabled` | `internal/maku/mcp.go:316-320` | 1 |
| Install | legacy skill and command never removed | `internal/maku/skill/skill.go` | 1 |
| Install | doctor checks neither the client's server entry nor `gh` | `internal/maku/doctor.go` | 1 |
| Results | JSON as text for start, answer, cancel | `internal/mcpwire/mcpwire.go:139-151` | 2 |
| Results | padded card for task | `internal/humanapi/tasktool.go:320-340` | 2 |
| Results | `next` shown with the text; `answer`'s `next` addressed to the human | `internal/maku/handoffnext.go:136-199`, `answer.go:460-522` | 2 |
| Words | "room", "Factory rooms", "Needs across rooms" in results | `internal/roomview/overview.go:106-108`, `needs.go:20` | 2 |
| Words | config keys, ZITADEL, bare codes in refusals | `internal/intake/refusal.go:71`, `internal/maku/client.go:141`, `roomwait.go:321` | 2 |
| Waits | no progress on handoff and start | `internal/humanapi/mcp.go:79`, `internal/maku/start.go:807-838` | 2 |
| No forms | start's `gh` heredoc; answer's dead end | `internal/maku/start.go:302-305`, `answer.go:326` | 2 |
| Codex | no annotations, so a prompt before every call | `internal/humanapi/mcp.go:261-267` | 2, 3 |
| Codex | no timeout set; environment scrubbed | `internal/maku/setup.go:53`; `codex-rs/rmcp-client/src/utils.rs:163-175` | 3 |
| Codex | doctor never finds its record | `internal/app/maku.go:795-804`; `codex-rs/codex-mcp/src/rmcp_client.rs:1533` | 3 |
| Docs | "four `/maku` verbs" for every client; Codex "live" | `website/content/docs/use/interfaces/cli.md:21-37`, `status.md:47` | 3 |
| Skill | `allowed-tools` for unused commands; "background task", "question tool" | `internal/maku/skill/maku-handoff/SKILL.md:6`, `:26`, `:42` | 4 |
| Skill | shell fallback files with `gh`, skips the planner and the form | `SKILL.md:82-87` | 4 |
| Skill | no words for sign-in, waiting, needs-you, completion; "Six tools" lists seven | `SKILL.md` | 4 |

### Codex, from its source

These describe `openai/codex` at `3cf6869` and are confirmed for a released version only by the
acceptance run.

| Fact | Where |
|---|---|
| Defaults: startup 30 s, tool 300 s (its docs say 10 s and 60 s) | `codex-rs/codex-mcp/src/rmcp_client.rs:127-128` |
| A stdio server inherits ten variables plus `env` and `env_vars`; `XDG_CONFIG_HOME` is not one | `codex-rs/rmcp-client/src/utils.rs:163-175` |
| Speaks `2025-06-18` unless the `mcp_2026_07_28` feature is on | `codex-rs/rmcp-client/src/protocol_mode.rs` |
| Declares itself `codex-mcp-client` | `codex-rs/codex-mcp/src/rmcp_client.rs:1533` |
| Asks before a call unless read-only, or neither destructive nor open-world | `codex-rs/core/src/mcp_tool_call.rs` |
| Logs progress; does not list prompts; reads server instructions (docs: first 512 characters) | `codex-rs/rmcp-client/src/logging_client_handler.rs`; Codex docs |
| Skills from `.agents/skills` and `~/.agents/skills`; `$name`, `/skills`, implicit | Codex docs |
| `agents/openai.yaml`: `interface.*`, `policy.allow_implicit_invocation`, `dependencies.tools` | `codex-rs/skills/src/interface.rs`, `metadata.rs` |
| `~/.codex/prompts` deprecated for skills | Codex docs |
| Plugins bundle skills and MCP servers (not in the IDE extension) | Codex docs |

### Feedback features across clients

| Feature | Claude Code | Codex | OpenCode |
|---|---|---|---|
| Form elicitation | yes | yes | yes |
| URL elicitation | yes | declared; shown at `2025-06-18` unknown | yes |
| Tool annotations | parallel reads | decide its approval prompt | not documented |
| Progress | not documented | logged only | not documented |
| Background tool calls | yes | no | no |
| Prompts as commands | yes | no | yes |

## Decisions taken with the owner

| Q | Decision | Spec |
|---|---|---|
| — | Scope: all four tracks | all |
| — | Direct-MCP slice 4 lands first; rendering is fixed once, in the broker | Speak human |
| — | Voice: the broker writes a fact block shown unchanged; the agent adds one line in the developer's language | Speak human D1, skill D2 |
| Q1 | The bar above | Stay connected D1 |
| Q2 | The sign-in link only through the client's URL prompt; otherwise the terminal line | Stay connected D4 |
| Q3 | Follow in the background where the client can; elsewhere hand back at once, and every block says what else waits | Speak human D12, skill D5 |
| Q4 | "Task" and "Maku" in agent-facing text only; CLI, UI and label unchanged | Speak human D4, skill D3 |
| Q5 | Codex CLI is the third acceptance client; IDE extension and desktop app untested | Codex D1 |
| Q6 | Annotations stay true; Codex asks once before acts | Speak human D8, Codex D7 |
| Q7 | No shell fallback in the skill | skill D4 |
| Q8 | Only facts the broker holds; no duration estimate | Speak human D10 |
| Q9 | `setup` removes the legacy skill and command it wrote, one line each | Stay connected D8 |
| Q10 | Cursor, Gemini, Copilot: shared gains only, "registered, not tested" | Codex D11 |
| Q11 | The relay is the path polished now; Codex's direct connection is measured, not switched on | Codex D10, D12 |
| Q12 | Goldens, a skill lint and one committed manual transcript per client | all |
| Q13 | This PR: the report, four specs, the plans for tracks 1 and 4 | — |

## Follow-ups this study does not cover

- **Cursor and Gemini CLI may have moved.** `cursor.com/docs` redirected to `docs.grok.com/build`
  ("Grok Build") and Gemini CLI's docs point to a migration to Antigravity CLI (`agy`). Neither was
  confirmed beyond the redirect and one page each. `maku setup cursor` and `maku setup gemini` paths
  should be checked before either is called tested.
- **Expected duration** on a block (rejected for now, Q8): needs history by task size.
- **The untracked `.cursor/skills/factory-handoff/` in the repository**: stale, uses removed tools and
  names deployment hosts; delete it locally.
- **Codex's docs and source disagree on timeouts.** The direct-MCP spec's "Codex cuts a tool call
  after 60 s" should be corrected once the acceptance run records the real value.
- **The approval link's URL prompt** keeps its `2025-11-25` gate (Stay connected A2); align it after
  the Codex run.

## Sources

- Codex: `learn.chatgpt.com/docs/extend/mcp`, `/docs/build-skills`, `/docs/custom-prompts`,
  `/docs/agent-configuration/agents-md`, `/docs/hooks`, `/docs/plugins`, `/docs/agent-approvals-security`
  (the `developers.openai.com/codex` pages redirect there); `github.com/openai/codex` at `3cf6869`
- Claude Code: `code.claude.com/docs/en/mcp`, `/skills`, `/plugins-reference`
- OpenCode: `opencode.ai/docs/mcp-servers/`, `/skills/`, `/commands/`, `/plugins/`
- Cursor: `docs.grok.com/build/agents-window/mcp`, `/agents-window/skills`
- Gemini: `geminicli.com/docs/tools/mcp-server/`, `antigravity.google/docs/cli/gcli-migration`
- MCP: `modelcontextprotocol.io/specification/versioning`, `/specification/2026-07-28/changelog`,
  `/extensions/client-matrix`
