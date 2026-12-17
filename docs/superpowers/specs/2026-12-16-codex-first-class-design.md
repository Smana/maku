# Codex as a first-class client: design

**Status:** design; decisions D1 to D12 settled with the owner in a grilling on 2026-12-16
(Q-numbers refer to that session, recorded in the study report). **Scope:** `internal/maku`
(`setup.go`: the Codex entry, its config keys; `doctor.go`: the client names, a Codex row;
`capabilities.go`), `internal/maku/skill` (one new embedded file, `agents/openai.yaml`),
`internal/app/maku.go` (`doctorClient`), `docs/superpowers/acceptance/` (new: the script and the
transcripts), the reader pages on clients, the CLI and status. **Sources:** [the coding-agent
experience study](../reports/2026-12-16-coding-agent-experience-study.md); `openai/codex` read at
`3cf6869` (2026-12-16). **Builds on, does not redo:** ADR 0059 (FA9: one `setup` command, no
per-client plugins), [`2026-12-03-direct-mcp-connection-design.md`](2026-12-03-direct-mcp-connection-design.md)
(D14 there: acceptance is Claude Code and OpenCode; this spec adds a third). **Depends on:**
[`2026-12-16-agent-speak-human-design.md`](2026-12-16-agent-speak-human-design.md) (tool
annotations, blocks, the footer) and [`2026-12-16-agent-stay-connected-design.md`](2026-12-16-agent-stay-connected-design.md)
(sign-in) for the acceptance run; the setup and doctor changes depend on neither. **Not here:** the
skill's text ([`2026-12-16-client-neutral-skill-design.md`](2026-12-16-client-neutral-skill-design.md)).

File and line references are as of `ffd02aeb`.

**Implementation status (2026-12-17):**
- Slice 1 (Codex `tool_timeout_sec = 900`, `XDG_CONFIG_HOME` passthrough, `DeclaredNames` + Codex sign-in doctor warning): `#986` (`feat/codex-setup-and-doctor`, merged)
- Slice 2 (embedded `agents/openai.yaml` for Codex skill metadata): `#987` (`feat/codex-skill-openai-yaml`, merged)
- Slice 3 (12-step acceptance script `docs/superpowers/acceptance/coding-agent-loop.md` + `status.md` & `use/interfaces/cli.md` relabelling): `#988` (`feat/codex-acceptance-script-and-docs`, merged)
- Remaining: Slice 4 — run the 12-step acceptance script against a live deployed broker on Claude Code, OpenCode, and Codex CLI, record transcripts, and promote Codex on `status.md` once green.

## Conclusion first

`maku setup codex` registers the same server and installs the same skill as for Claude Code, and
nothing else. No one has recorded a full loop in Codex; the direct-MCP spec says its support "is
unconfirmed", while the status page lists it as live. What Codex needs is small and specific:

1. **Config that fits Codex.** An explicit tool timeout, and the one environment variable Maku
   needs that Codex does not pass to a server.
2. **A skill Codex presents well.** `agents/openai.yaml` beside `SKILL.md`: a display name, a short
   description, and the `maku` server declared as the skill's dependency.
3. **Honest tools.** The annotations from the Speak human spec stop Codex asking before every read.
4. **Proof.** One scripted run on a named Codex CLI version, its transcript committed. Until it
   exists, the docs say "registered, not tested".
5. **Docs that match.** Codex is asked in plain language or with `$maku-handoff`; there is no
   `/maku` in Codex.

| Moment | Today | After |
|---|---|---|
| `maku setup codex` | `codex mcp add maku -- maku mcp` and the skill (`setup.go:90-95`) | the same, plus `tool_timeout_sec`, `XDG_CONFIG_HOME` when set, and `agents/openai.yaml` |
| Developer sets `XDG_CONFIG_HOME` | Codex starts `maku mcp` without it; Maku reads `~/.config` and finds no login | the variable is passed; the login is found |
| A form stays open | cut by Codex's tool timeout: 60 s in its docs, 300 s in its source today | 900 s, as for OpenCode |
| Codex and reads | Codex asks before `task`, `inbox`, `wait`: no tool is annotated | no prompt for reads and planning |
| `maku doctor --client codex` | "not measured yet", always: Codex declares itself `codex-mcp-client` and doctor looks for `codex` (`maku.go:795-804`) | reads the measured record |
| The docs | "four `/maku` verbs" for every client (`use/interfaces/cli.md:21-37`); Codex "live" (`status.md:47`) | `$maku-handoff` or plain language; tested clients named, the rest "registered, not tested" |
| Proof | none | a committed transcript on a named version |

## Evidence

| # | Finding | Where |
|---|---|---|
| E1 | Codex's entry: `codex mcp add maku -- {CMD} mcp`, user scope; `--project` prints a TOML snippet; no command directory | `internal/maku/setup.go:53`, `:90-95` |
| E2 | Only OpenCode gets a raised tool timeout, by an edit to the entry `setup` registered | `internal/maku/setup.go:49-52`, `:465-515` |
| E3 | `doctorClient` maps only `claude` to the name the client declares | `internal/app/maku.go:795-804` |
| E4 | Codex initializes as `codex-mcp-client`, title "Codex" | `codex-rs/codex-mcp/src/rmcp_client.rs:1533` |
| E5 | Codex's defaults in source: startup 30 s, tool 300 s. Its docs say 10 s and 60 s; Maku's direct-MCP spec says "Codex cuts a tool call after 60 s" | `codex-rs/codex-mcp/src/rmcp_client.rs:127-128`; the study report |
| E6 | A stdio server started by Codex inherits `HOME`, `LOGNAME`, `PATH`, `SHELL`, `USER`, `LANG`, `LC_ALL`, `TERM`, `TMPDIR`, `TZ` (and one macOS variable), plus what the entry's `env` and `env_vars` name | `codex-rs/rmcp-client/src/utils.rs:163-175` |
| E7 | Maku's login file is under `os.UserConfigDir()`, which follows `XDG_CONFIG_HOME` | `internal/maku/config.go:141` |
| E8 | `codex mcp add` takes `--env KEY=VALUE`; it has no flag for a timeout | `codex-rs/cli/src/mcp_cmd.rs:141-145` |
| E9 | Codex speaks MCP `2025-06-18` unless a feature flag is on; the relay sends URL prompts only at `2025-11-25` | `codex-rs/rmcp-client/src/protocol_mode.rs:21-52`; `internal/maku/roomwait.go:341` |
| E10 | Codex asks before an MCP call unless the tool is read-only, or neither destructive nor open-world; it logs progress, does not list prompts, and reads server instructions | `codex-rs/core/src/mcp_tool_call.rs`; the study report |
| E11 | Codex loads skills from `~/.agents/skills` and `.agents/skills`, invokes them by `$name`, the `/skills` picker or on its own; it reads `agents/openai.yaml` for `interface.display_name`, `short_description`, `default_prompt`, `policy.allow_implicit_invocation` and `dependencies.tools` | `codex-rs/skills/src/interface.rs:16-73`; the study report |
| E12 | `~/.codex/prompts` is deprecated in favour of skills | the study report |
| E13 | The docs disagree: "four `/maku` verbs" for any client, against "written only for `claude` and `opencode`" | `website/content/docs/use/interfaces/cli.md:21-37`; `website/content/docs/reference/cli.md:80` |
| E14 | The client label allow-list already has `codex` | `internal/mcpobs/mcpobs.go:135` |

Codex facts marked with a source path describe the code on 2026-12-16, not a documented contract.
The acceptance run (D9) is what confirms them for a released version.

## Decisions

| # | Decision | Rejected |
|---|---|---|
| D1 | Codex CLI is the third acceptance client, beside Claude Code and OpenCode. The Codex IDE extension and desktop app read the same `config.toml` and skill folders and are documented as "shares the setup, not tested" (Q5). | Two Codex acceptance surfaces; best effort |
| D2 | `maku setup codex` stays the one way in. No Codex plugin. | A plugin: against ADR 0059 FA9, and unsupported by the IDE extension |
| D3 | After `codex mcp add`, `setup` sets `tool_timeout_sec = 900` in the `[mcp_servers.maku]` table it just registered, by a line edit bounded to that table. If the table is not found in that form, `setup` prints the line to add and changes nothing. The `--project` snippet carries the same key. | Relying on Codex's default (it has changed between docs and source); editing any other part of the file |
| D4 | When `XDG_CONFIG_HOME` is set as `setup` runs, the entry is registered with `--env XDG_CONFIG_HOME=<its value>`. Nothing else is passed: Maku's login is a file and needs no keyring variable. | `env_vars` for a list of desktop variables Maku does not read |
| D5 | The skill ships `agents/openai.yaml`: display name, short description, a default prompt, implicit invocation allowed, and the `maku` MCP server as its dependency. It is installed for every client; the others ignore it. | A Codex-only install path; `~/.codex/prompts` |
| D6 | No `/maku` for Codex. The docs give two ways to ask: plain language, and `$maku-handoff`. | A command or prompt file |
| D7 | Annotations stay true. Codex asks once before `start`, `answer` and `cancel`, then Maku's form appears. `setup` writes no approval setting (Q6). | Pre-approving Maku's tools in Codex's config; false annotations |
| D8 | Doctor knows each client by the names it declares: `codex` reads the record of `codex-mcp-client`. The table of names lives in one place, with `claude` → `claude-code` and OpenCode's `cli`. | A special case per client in `doctorClient` |
| D9 | A scripted acceptance run, the same script for all three clients, with the transcript committed under `docs/superpowers/acceptance/`. It records the client's version, what it declared, and each step's result (Q12). | Support claimed from reading source |
| D10 | The run also measures, without changing the default: whether Codex shows a URL prompt at `2025-06-18` (for sign-in); whether a direct connection registers and signs in (`codex mcp add maku --url … --oauth-client-id maku-mcp`) (Q11). | Switching Codex to the direct connection in this work |
| D11 | Reader pages name the tested clients (Claude Code, OpenCode, Codex CLI once D9 has run) and mark Cursor, Gemini and Copilot "registered, not tested" (Q10). | Listing all six as live; removing the untested targets |
| D12 | The relay stays the default path for Codex (Q11). | Direct now |

## Facts this design rests on

- `setup` already edits the entry it registered for one client (OpenCode's `timeout.execution`,
  `setup.go:465-515`) and already rewrites a TOML table by text for the legacy `factory` entry
  (`setup_test.go:621`). D3 follows both precedents.
- Forms wait on a person. After direct-MCP slice 4, `wait` is bounded at 50 s, so only `start`,
  `answer` and `cancel` can outlast a short timeout.
- Agent Skills clients ignore files and front-matter keys they do not know.
- `maku doctor --client <c>` prints what the capabilities record holds for a client name
  (`doctor.go:392-443`); the relay writes that record at `initialize` (`mcp.go:224-227`).

## The changes

### 1. The Codex entry (D3, D4)

```go
"codex": {Name: "codex",
    Remove:  []string{"codex", "mcp", "remove", "factory"},
    Add:     []string{"codex", "mcp", "add", "maku", "{ENV}", "--", "{CMD}", "mcp"},
    ...
```

- `{ENV}` expands to `--env`, `XDG_CONFIG_HOME=<value>` when the variable is set and absolute, and
  to nothing otherwise. The value is a directory path, not a secret.
- After a successful `Add`, `setCodexTimeout(path string) (changed bool, err error)` reads
  `~/.codex/config.toml`, finds the line `[mcp_servers.maku]`, and within that table (up to the
  next line starting with `[`) replaces a `tool_timeout_sec` line or inserts
  `tool_timeout_sec = 900` after the header. Other bytes are untouched. A symlinked config is not
  written through. Not found: print
  `add to [mcp_servers.maku] in ~/.codex/config.toml: tool_timeout_sec = 900`.
- `codexTOML` (the snippet) becomes:

```toml
[mcp_servers.maku]
command = "{CMD}"
args = ["mcp"]
tool_timeout_sec = 900
```

  with an `env = { XDG_CONFIG_HOME = "…" }` line when D4 applies.
- `--print` shows the command and the line it would set, and writes nothing.

### 2. `agents/openai.yaml` (D5)

Embedded at `internal/maku/skill/maku-handoff/agents/openai.yaml`, installed by the existing walk
(`skill.go:54-81`):

```yaml
interface:
  display_name: "Maku"
  short_description: "Hand work to Maku and follow it"
  default_prompt: "Hand this to Maku: "
policy:
  allow_implicit_invocation: true
dependencies:
  tools:
    - type: "mcp"
      value: "maku"
      transport: "stdio"
      description: "Maku's tools, registered by maku setup codex"
```

The plan confirms each key against the Codex release used for the acceptance run before the file
is committed; a key that release does not read is dropped.

### 3. Doctor's client names (D8)

```go
// declaredNames are the names each maku setup client gives at initialize, newest first.
var declaredNames = map[string][]string{
    "claude":   {"claude-code", "claude"},
    "codex":    {"codex-mcp-client", "codex"},
    "opencode": {"opencode", "cli"},
}
```

`doctorClient` returns the first name with a record. `formsGaps` is unchanged. A Codex row is added
when the record shows no URL prompts or a protocol older than `2025-11-25`:
`sign-in from the agent is not available in this Codex: run maku login in a terminal when asked`.

### 4. The acceptance script (D9, D10)

`docs/superpowers/acceptance/coding-agent-loop.md`: twelve steps, each with what to type and what
must be seen.

| # | Step | Must be seen |
|---|---|---|
| 1 | `maku setup <client>` on a clean profile | one server entry, one skill, no legacy file; `maku doctor --client <client>` all green |
| 2 | Start the client; list tools | the seven everyday tools, with titles |
| 3 | "Hand this to Maku: <a one-line docs fix>" | the skill is used without a slash command; one line of the agent's, then the block |
| 4 | The planner's question | asked once, with its recommendation; the answer passed as typed |
| 5 | The plan, then the start form | no "shall I start?" from the agent; the client's prompt (if any), then Maku's form |
| 6 | Following | background follow where the client has it; otherwise control returns and the block says so |
| 7 | "How is it going?" | `task`'s block, no prompt from the client |
| 8 | A task that asks a question | `answer`'s form; the block after it |
| 9 | "Anything waiting on me?" | `inbox`'s block, no prompt from the client |
| 10 | Delete the login file, ask again | the server is still connected; the sign-in prompt, or the terminal line; the call then works |
| 11 | "Cancel it" | the form; the stopped block |
| 12 | Same request written in French | a French line, the block unchanged |

Extra rows for Codex only (D10): the protocol version and elicitation modes it declared; whether a
URL prompt is shown; whether `codex mcp add maku --url <broker>/mcp --oauth-client-id maku-mcp`
followed by `codex mcp login maku` reaches a tool list.

A transcript is `docs/superpowers/acceptance/<date>-<client>-<version>.md`: the table with a
result per row (pass, fail, or what was seen), the client's declared name and capabilities from the
capabilities record, and the pasted conversation with tokens and personal names removed.

### 5. Reader pages (D6, D11)

- `use/interfaces/cli.md`: a per-client table: how to ask (plain language everywhere; `/maku` in
  Claude Code and OpenCode; `$maku-handoff` in Codex), whether following runs in the background.
- `reference/cli.md`: `maku setup codex` (what it writes, the timeout line, the environment
  variable); the client table with a "tested on" column; the sentence that says the direct
  connection works "without installing `maku`" is narrowed to what is true once slice 4 has merged.
- `status.md`: tested clients named with their versions; Cursor, Gemini and Copilot as
  "registered, not tested".
- A short Codex section: approvals (Codex asks before `start`, `answer`, `cancel`; "always allow"
  is the developer's choice), `mcp_elicitations` (if turned off in Codex's approval policy, forms
  are declined and the block gives the command to run instead), the IDE extension and desktop app.

## Security

- **`setup` weakens nothing in Codex.** It writes a timeout and, when set, one directory path. It
  writes no approval mode, no `enabled_tools`, no trust setting.
- **The edit is bounded:** one line in the one table `setup` registered, never through a symlink,
  and nothing when the table is not found in the expected form.
- **No secret on argv:** `--env XDG_CONFIG_HOME=…` is a path. The token stays in Maku's file.
- **Annotations are true** (the Speak human spec, D8): Codex's prompt before an act that reaches
  GitHub is kept.
- **Transcripts are scrubbed** before commit: no token, device code, e-mail address or private
  repository name.

## Observability

- `client="codex"` is already an allowed label value (`mcpobs.go:135`). The plan checks that
  `codex-mcp-client` maps to it and adds the mapping if not.
- No new metric.

## Tests

- **`setup_test.go`:** the Codex goldens gain the timeout line; `{ENV}` present with
  `XDG_CONFIG_HOME` set, absent without, refused when relative.
- **`setCodexTimeout`, table-driven:** inserts after the header; replaces an existing value; leaves
  a file with comments and other tables byte-identical elsewhere; does nothing for an inline table
  or a missing table and reports it; refuses a symlink.
- **`skill_test.go`:** `agents/openai.yaml` is installed, parses as YAML, names the `maku` server.
- **`doctor_test.go`:** `--client codex` reads a record stored under `codex-mcp-client`; the Codex
  row appears for a record without URL prompts.
- **Docs gate:** the reader pages pass `task docs`.
- **Manual:** the acceptance transcripts for Claude Code, OpenCode and Codex CLI.

## Slices

| # | Slice | Proves | Needs |
|---|---|---|---|
| 1 | The Codex entry: timeout, environment; doctor's client names | setup and doctor are right for Codex | nothing |
| 2 | `agents/openai.yaml` | Codex presents the skill and knows its server | nothing |
| 3 | The acceptance script; the reader pages relabelled "registered, not tested" | the docs stop over-claiming | nothing |
| 4 | The three acceptance runs and their transcripts; Codex named as tested | the loop works in Codex, on a named version | Speak human, Stay connected and the skill merged |

One pull request per slice. Slices 1 to 3 can start at once. The plan is written with the Speak
human plan, after direct-MCP slice 4 merges.

## Assumed, not put to the owner

- **A1.** 900 s, the value OpenCode's entry already uses.
- **A2.** `--project` keeps printing a snippet for `.codex/config.toml` instead of writing it: Codex
  reads a project config only in a trusted project, and `setup` does not decide trust.
- **A3.** Only `XDG_CONFIG_HOME` is passed (D4). The research suggested keyring variables; Maku reads
  none.
- **A4.** Transcripts live under `docs/superpowers/acceptance/`, a new directory.
- **A5.** If the run shows Codex does not render a URL prompt, Codex keeps the terminal line for
  sign-in. That is a recorded gap against the "never leave the agent" bar, to revisit when Codex's
  `2026-07-28` support is on by default.

## Not in this spec

- A Codex plugin or marketplace entry.
- The direct connection as Codex's default (direct-MCP slice 6).
- Codex hooks or `notify` to tell the developer a task needs them: Codex has no event for it.
- Cursor (its docs now redirect to a product named Grok Build) and Gemini CLI (reported replaced by
  Antigravity CLI): both findings are unverified and recorded in the study report as a follow-up.
- The Codex IDE extension and desktop app as tested surfaces.

## Reader pages

Listed in section 5.

## References

- [Coding-agent experience study](../reports/2026-12-16-coding-agent-experience-study.md)
- `openai/codex` at `3cf6869`: `codex-rs/codex-mcp/src/rmcp_client.rs`, `codex-rs/rmcp-client/src/utils.rs`,
  `codex-rs/rmcp-client/src/protocol_mode.rs`, `codex-rs/skills/src/interface.rs`, `codex-rs/cli/src/mcp_cmd.rs`
- ADR 0059, the factory from your coding agent
- [Direct MCP connection: design](2026-12-03-direct-mcp-connection-design.md)
