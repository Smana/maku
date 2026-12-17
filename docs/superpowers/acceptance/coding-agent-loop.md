# Coding-agent acceptance script

Run the same twelve steps on each acceptance client (Claude Code, OpenCode, Codex CLI). Save the
result as `docs/superpowers/acceptance/<YYYY-MM-DD>-<client>-<version>.md` with:

- the client's name and exact version,
- the client's declared capabilities from `capabilities.json`,
- the table below with a result per row (`pass`, `fail`, or what was observed),
- the scrubbed conversation transcript (tokens, device codes, e-mail addresses and private
  repository names removed).

## Steps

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

## Extra rows for Codex CLI

Record these without changing the default relay path:

| # | Measurement | Record |
|---|---|---|
| C1 | Protocol version and elicitation modes declared at `initialize` | exact `capabilities.json` entry |
| C2 | URL prompt rendering under `2025-06-18` (step 10) | rendered URL prompt, or fell back to terminal line |
| C3 | Direct connection registration and OAuth sign-in (`codex mcp add maku --url <broker>/mcp --oauth-client-id maku-mcp` then `codex mcp login maku`) | whether `tools/list` succeeds |
| C4 | Actual default tool timeout without `tool_timeout_sec` | observed timeout (60 s vs 300 s) |
