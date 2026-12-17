# Speak human: results a coding agent can relay: design

**Status:** design; decisions D1 to D13 settled with the owner in a grilling on 2026-12-16
(Q-numbers refer to that session, recorded in the study report). **Scope:** `internal/roomview`
(one new renderer, the block), `internal/humanapi` (`mcp.go`, `handoff.go`, `inbox.go`,
`tasktool.go`, `gate.go`, and the files direct-MCP slice 4 adds: `mcpstart.go`, `mcpwait.go`,
`mcpanswer.go`, `mcpcancel.go`), `internal/mcpwire` (the result helpers, tool annotations),
`internal/intake/refusal.go`, `internal/maku` (`mcp.go`, `handoffnext.go`, the local checkout
tools), `internal/app/maku.go` (`start --plan`), the reader pages on the CLI interface and the API reference. **Sources:** [the coding-agent
experience study](../reports/2026-12-16-coding-agent-experience-study.md). **Builds on, does not
redo:** ADR 0059 (FA2: the broker renders views as tool text plus `structuredContent`; FA4: starting
is a form field, never a tool argument; FA7: approvals stay on the page),
[`2026-12-03-direct-mcp-connection-design.md`](2026-12-03-direct-mcp-connection-design.md) (D5 no
approval over MCP, D7 the bounded wait, D8 a question is a form, else text). **Depends on:**
direct-MCP slice 4 merged (`feat/direct-mcp-slice4`, plan
[`2026-12-03-direct-mcp-slice4-developer-loop-plan.md`](../plans/2026-12-03-direct-mcp-slice4-developer-loop-plan.md)):
it moves `start`, `wait`, `answer` and `cancel` to the broker, where this spec renders them.
**Not here:** connection and sign-in results ([`2026-12-16-agent-stay-connected-design.md`](2026-12-16-agent-stay-connected-design.md));
the skill's words ([`2026-12-16-client-neutral-skill-design.md`](2026-12-16-client-neutral-skill-design.md));
Codex's config ([`2026-12-16-codex-first-class-design.md`](2026-12-16-codex-first-class-design.md)).

File and line references are as of `ffd02aeb`; those marked *(slice 4)* are as of `a7e972cb`.

**Implementation status (2026-12-17):**
- Part 1 (`roomview.Block`, `BlockStates`, `mcpwire.BlockResult`, `ToolAnnotations`, `refusals.go`, tool titles & annotations): `#992` (`feat/speak-human-block`, merged)
- Part 2 (`blockResult`, `otherWaitingCount` footer D12, `rate_limited` as `BlockResult` D6, `start`/`answer`/`cancel` blocks + D7 no-forms terminal commands, `maku start --plan <id>`): `#995` (`feat/speak-human-tools`, merged)
- Part 3 (`inbox`/`task`/`wait`/`handoff` blocks, capability-neutral phrasing in `internal/maku`, Track 2 reader docs): `feat/speak-human-remaining-tools` (in progress)
- Remaining: optional streaming `notifications/progress` (D9) on long-running `handoff`/`start` calls, deleting legacy `renderTaskText` once sponsored callers no longer read `taskEnvelope.Text`, and live acceptance against a deployed broker.

## Conclusion first

A developer reads Maku through their coding agent. Today three of the seven everyday tools answer
with JSON printed as text, one with a space-padded card that collapses in a chat, and refusals
carry codes, config keys and the identity provider's name. The skill says "show the text as it is",
so that is what the developer gets. Five rules:

1. **One block.** Every result of an everyday tool is a short Markdown block written for the
   developer: a headline, a state line, what happens next, a link. One renderer makes all of them.
2. **Two audiences, kept apart.** The developer's block is shown unchanged. What the agent should do
   next travels beside it, marked for the assistant, and never inside it.
3. **Plain words.** "Task" and "Maku"; a refusal says what happened and what to do; the code is in
   `structuredContent`, not in the sentence.
4. **Only what is known.** Every line is a fact the broker holds. No estimate.
5. **Nothing is missed.** Every block ends with what else waits on the developer, so a client that
   cannot follow in the background loses nothing.

| Moment | Today | After |
|---|---|---|
| `start` succeeds | `{"filed":true,"started":true,"url":"…","next":"call wait…"}` as text *(slice 4, `mcpstart.go:78`)*; before slice 4 the relay's JSON (`internal/maku/start.go:790-802`) | **Started: #412 Add retry to the uploader** and three lines |
| `task` | a card padded to column 60 with ten-wide labels (`tasktool.go:320-340`) | the same facts as a Markdown block |
| `inbox` | "**Factory rooms**", "call `rooms_list` with `all: true`", a `maku needs --since` hint (`roomview/overview.go:106-108`, `:145`; `roomview/needs.go:25`) | "**Waiting on you**", tasks only, no tool or command the agent cannot use |
| `wait` returns | a card, or a table and "nothing new yet"; no `next` | a block naming what changed; the agent's part says whether to wait again |
| A refusal | `mcp_off: … human.mcp.enabled`; "your ZITADEL user is not active"; `Room <id>: needs_you.` (`maku/mcp.go:316`, `maku/client.go:141`, `maku/roomwait.go:321`) | what happened, what to do; the setting named only as something to pass to whoever runs Maku |
| Rate limited | a JSON-RPC error (`humanapi/mcp.go:242`) | a block: "Maku is busy. Try again in a few seconds." |
| Client shows no forms | `start` returns a `gh` heredoc that files and does not start; `answer` returns "nothing was written" (`maku/start.go:302-305`, `maku/answer.go:326`) | the block gives the one command: `maku start …`, `maku answer …` |
| Codex asks before every call | no tool has an annotation (`humanapi/mcp.go:261-267`) | reading and planning tools are marked; Codex runs them without asking |
| A task ends | no summary | outcome, pull request, time and cost in one block |
| Developer is on a client that cannot follow | nothing tells them a task needs them | "Also waiting on you: 2 tasks" under every block |

## Evidence

| # | Finding | Where |
|---|---|---|
| E1 | `mcpwire.ToolResult` prints the structured value as JSON text; `start`, `answer`, `cancel` and every advanced tool use it | `internal/mcpwire/mcpwire.go:139-151`; `internal/maku/start.go`, `answer.go`, `cancel.go` |
| E2 | `task` is rendered with `strings.Repeat(" ", pad)` | `internal/humanapi/tasktool.go:320-340` |
| E3 | `handoff` appends `next:` as a second text block and also sets `structuredContent.next`; the skill says "never show `next`" | `internal/maku/handoffnext.go:136-199`; `skill/maku-handoff/SKILL.md:19` |
| E4 | `answer`'s `next` values are instructions to the developer ("re-apply factory/ready to restart the task"), in a field the skill says is for the agent | `internal/maku/answer.go:460`, `:496`, `:508`, `:522` |
| E5 | Tool arguments say `task`; results say "room", "Factory rooms", "Needs across rooms", "You have no open rooms to watch." | `internal/roomview/overview.go:106-108`, `needs.go:20`; `internal/maku/roomwait.go:215`, `roomref.go:26` |
| E6 | Refusals carry operator settings and an identity provider's name | `internal/maku/mcp.go:316`; `internal/intake/refusal.go:71`; `internal/maku/start.go:950-954`; `internal/maku/client.go:141` |
| E7 | Bare broker errors with no next step: "no such room", "rooms unavailable", "log unavailable" | `internal/humanapi/gate.go:24-28`, `mcp.go:415` |
| E8 | `handoff` can take 25 s (the planner), `start` waits up to 5 min on the form and 60 s for the task to appear, with no progress | `internal/humanapi/mcp.go:79`; `internal/maku/mcp.go:41`, `start.go:807-838` |
| E9 | Progress is sent for `wait` only, and only with a progress token | `internal/maku/roomwait.go:231`, `localtools.go:306-318` |
| E10 | No tool carries a title or an annotation; a tool entry is name, description, input schema, output schema, execution | `internal/humanapi/mcp.go:261-267` |
| E11 | Codex asks before a call unless the tool is read-only, or is marked neither destructive nor open-world; it logs progress and shows none | `openai/codex` at `3cf6869`, `core/src/mcp_tool_call.rs`, `rmcp-client/src/logging_client_handler.rs` |
| E12 | `internal/roomview` is "the one place that makes untrusted text inert", with Markdown, text and Slack formats | `internal/roomview/card.go:30-87` |
| E13 | The relay overwrites `handoff`'s description and argument help | `internal/maku/handoffnext.go:19-47` |

## Decisions

| # | Decision | Rejected |
|---|---|---|
| D1 | Every everyday tool's result is one Markdown block for the developer, shown unchanged by the agent, which adds one line of its own (the owner's choice on voice). | JSON as text; the agent phrasing structured facts |
| D2 | A result has up to three parts: the developer's block (a text part, `annotations.audience: ["user"]`); the agent's part (a text part, `annotations.audience: ["assistant"]`, one sentence); and `structuredContent` with the facts, `state`, `code` and `next`. `next` never appears in the developer's block. | `next:` appended to shown text; `structuredContent` alone (not every client hands it to the model) |
| D3 | One renderer, `roomview.Block`, makes every block from one input type. Tools build the input; none builds text. | A formatter per tool |
| D4 | What a developer reads says "task" and "Maku". "Room" stays in the advanced `room_*` tool names and nowhere in an everyday result (Q4). | Renaming the advanced tools, the CLI or the UI in this work |
| D5 | Every refusal and failure is a tool result with `isError: true` and the same block: what happened, what to do. The code goes in `structuredContent.code`. A setting an operator owns appears only as "ask whoever runs Maku (setting: `x`)". No identity provider is named. | Codes and keys in the sentence; JSON-RPC errors for conditions a developer can act on |
| D6 | Rate limiting is a tool result, not a JSON-RPC error. | — |
| D7 | Without forms, `start`, `answer` and `cancel` return a block with the one command the developer runs (`maku start --plan <id>`, `maku answer <task> "<text>"`, `maku cancel <task>`) and the task page link. `--plan` is new: it files the kept plan after the CLI's own confirmation, without planning again. Nothing is filed, written or stopped by the tool. | A `confirm: true` argument (ADR 0059 FA4); a `gh` heredoc that files and does not start |
| D8 | Every tool entry has a `title` and annotations that are true: `task`, `inbox`, `wait` read-only; `handoff` not read-only, not destructive, closed-world; `start`, `answer` open-world; `cancel` destructive and open-world (Q6). | Annotations chosen to avoid a client's prompt |
| D9 | Progress notifications are sent for `handoff`, `start` and `wait` when the client sent a progress token. No result depends on them: each block says what happens next. | Relying on progress (Codex shows none) |
| D10 | The block shows only facts the broker holds: state, time elapsed, cost so far, links, what happens next. No expected duration (Q8). | "Usually about N min" |
| D11 | When a task ends, its block is a summary: outcome, pull request, time, cost. | — |
| D12 | Every block ends with one line when other tasks wait on the developer: "Also waiting on you: N tasks". It is omitted at zero, and in `inbox`, which is that list (Q3). | A separate nudge tool; nothing |
| D13 | Blocks are golden files; `task check` refuses a block that changed without its golden (Q12). | Asserting on substrings |

## Facts this design rests on

- MCP content parts take `annotations.audience` (`"user"`, `"assistant"`). A client that ignores the
  annotation shows the model both text parts; the agent's part is one sentence addressed to the
  agent, and the skill and the server instructions say never to show it.
- MCP tools take `title` and `annotations` (`readOnlyHint`, `destructiveHint`, `idempotentHint`,
  `openWorldHint`). Hints are advisory; Codex uses them for its approval prompt (E11).
- `mcpwire.ToolResultText(text, data)` *(slice 4, `mcpwait.go:309`)* already builds a result from a
  text and a structured value.
- After slice 4, `wait` on the broker is bounded at 50 s unless the client runs it as a task
  (direct-MCP D7), under every documented tool timeout.
- `summary.Summary` carries what a block needs: the issue, the status, `NeedsYou`, the pull request,
  spend (`internal/summary/summary.go:238-294`). `inbox` already counts what waits on the caller.
- `maku answer <task> "<one line>"` and `maku cancel <task> [--discard]` exist (`internal/app/maku.go:83`,
  `:109`). `maku start` takes a request sentence and plans it again (`maku.go:1188-1205`); it has no
  way to start a plan that `handoff` already made. D7 adds one.

## The block

### Grammar

```text
**<headline>**
<state line>
<need line>            (only when the task waits on the developer)
Next: <what happens next, or what the developer can do>
[Task page](<url>) · [Pull request](<url>)
Also waiting on you: <N> tasks
```

- **Headline:** the state word, then the task: `Started: #412 Add retry to the uploader`. With no
  issue yet, the plan's title. Repository in parentheses when the caller has tasks in more than one.
- **State line:** `Running · 14 min · $0.82`. Parts the broker does not hold are left out.
- **Need line:** `Needs you: a question about the retry limit`, in the words `needPhrase` already
  uses (`roomview/overview.go:226`).
- **Next:** one sentence for the developer. Never a tool name, never a command the agent would run.
  Only D7's blocks carry a command, for the developer to run.
- **Links:** only the task page and the pull request, built by the broker from its own configured
  URLs.
- **Footer:** D12.

Untrusted text (an issue title, an agent's words) goes through `roomview`'s existing `text`,
`quoted` and `token` helpers. A block is at most 1,200 characters; the headline's title is cut at 80.

### States

A closed list, `roomview.BlockState`. The skill's "How to speak" table has one row per entry.

| State | Headline word | When |
|---|---|---|
| `question` | Question | `handoff` needs one answer |
| `plan_ready` | Plan ready | `handoff` has a plan |
| `started` | Started | `start` filed and started |
| `running` | Running | `task`, or `wait` with nothing new |
| `needs_you` | Needs you | a question, an approval, a blocked run |
| `pr_opened` | Pull request opened | `wait`, `task` |
| `finished` | Finished / Stopped / Failed, by outcome | the task ended |
| `unchanged` | Not started / Not answered / Not cancelled | a form was declined or not answered; D7's blocks |
| `signed_out` | (the Stay connected spec's blocks) | no valid login |
| `refused` | (the refusal's own first sentence) | a refusal or a failure |

### Examples

`start`, a client with forms:

```markdown
**Started: #412 Add retry to the uploader**
Planning · just now
Next: Maku plans, writes and reviews it. You are asked only if it needs you.
[Task page](https://maku.example/r/acme-api-412)
Also waiting on you: 2 tasks
```

Agent's part: `Follow this task with wait if your client can run it in the background; otherwise stop here.`

`wait`, a question came up:

```markdown
**Needs you: #412 Add retry to the uploader**
Waiting on your answer · 9 min · $0.31
Needs you: how many retries before giving up?
Next: answer here, or on the task page.
[Task page](https://maku.example/r/acme-api-412#q-3)
```

Agent's part: `Call answer with this task; its form shows the question.`

The task ends:

```markdown
**Finished: #412 Add retry to the uploader**
Merged · 41 min · $1.94
[Pull request](https://github.com/acme/api/pull/431) · [Task page](https://maku.example/r/acme-api-412)
```

`start`, a client without forms (D7):

```markdown
**Not started: Add retry to the uploader**
This agent cannot show Maku's confirmation, so nothing was filed. The plan is kept.
Next: run this in a terminal to confirm and start it:
`maku start --plan p_8f3a`
```

A refusal (D5):

```markdown
**Maku cannot plan this yet.**
Planning is turned off on this deployment.
Next: ask whoever runs Maku to turn it on (setting: `human.intake.plan.internal`).
```

`structuredContent`: `{"state":"refused","code":"planning_off"}`.

## The changes

### 1. `roomview.Block`

```go
// BlockIn is everything a block may say. Tools fill it; Block alone writes the text.
type BlockIn struct {
    State    BlockState
    Outcome  string          // finished only: merged, stopped, failed, as summary names them
    Title    string          // untrusted
    Issue    int
    Repo     string          // shown only when Mixed
    Mixed    bool
    Elapsed  time.Duration   // zero: left out
    MicroUSD int64           // zero: left out
    Need     *summary.Need
    Lines    []string        // refusals and unchanged: the plain sentences, trusted, from the catalogue
    Next     string          // trusted, from the catalogue
    Command  string          // D7 only
    PageURL  string
    PRURL    string
    Waiting  int             // D12; zero: no footer
}

// Block writes the developer's block for in, in Markdown.
func Block(in BlockIn) string
```

`roomview` stays free of Kubernetes and of `humanapi`. The padded card (`renderTaskText`) is
deleted; `maku status` keeps its own terminal rendering.

### 2. One result helper

`mcpwire.BlockResult(block, agent string, data any, isError bool)` returns the three-part result of
D2. `ToolResult` (JSON as text) remains for the advanced tools only; a test lists the tools allowed
to call it.

### 3. Each everyday tool

| Tool | Builds | Agent's part |
|---|---|---|
| `handoff` | `question` (the question and its recommendation stay in `structuredContent` for the client's question tool) or `plan_ready` (the plan's Markdown follows the block, unchanged) | "Ask the developer this one question…" / "Call start with this id now." |
| `start` | `started`, or `unchanged` | "Follow with wait if your client can run it in the background; otherwise stop here." |
| `inbox` | a list block: `**Waiting on you**`, one line per task (`#412 Add retry · a question · 9 min`), or `**Nothing is waiting on you.**` | none |
| `task` | the block for the task's current state | when it needs the developer: "Call answer with this task." |
| `wait` | the block for what changed, or `running` with "Nothing new yet." | "Call wait again." on a timeout; else what the state calls for |
| `answer` | `running` ("Your answer was recorded.") or `unchanged` | none |
| `cancel` | `finished` with outcome stopped, or `unchanged` | none |

The relay stops rewriting `handoff`'s description and adding its `next:` block
(`handoffnext.go:19-47`, `:136-199`): the broker's entry and result are already right.

Tool descriptions follow the skill's wording rules: no "background task" or "question tool" as if
every client had one. Today they appear in `handoffnext.go:100`, `start.go:601-602`, `:792-793` and
`wait`'s description (`roomwait.go:51`); the broker's copies after slice 4 are rewritten as "if your
client can keep a call running in the background" and "if your client can ask a multiple-choice
question".

### 4. The refusal catalogue

One table, `internal/humanapi/refusals.go`, from a code to `{Lines, Next}`. Every place that today
builds a refusal string for an everyday tool returns a code instead. It covers, at least:
`planning_off`, `access_off`, `github_not_linked`, `task_not_found`, `task_ambiguous` (with the
candidates as lines), `issue_changed`, `not_watching`, `rate_limited`, `unavailable`, `too_large`,
`repository_not_allowed`. A test fails when a code reaches `BlockResult` without an entry. The
connection codes (`signed_out_terminal`, `unreachable`, `turned_off`, `wrong_token`) are the Stay
connected spec's and move into the same catalogue's shape when both have landed.

### 5. Annotations and titles (D8)

| Tool | `title` | read-only | destructive | open-world |
|---|---|---|---|---|
| `handoff` | Plan a piece of work | no | no | no |
| `start` | Confirm and start | no | no | yes |
| `inbox` | What is waiting on me | yes | — | no |
| `task` | Where a task stands | yes | — | no |
| `wait` | Wait for a change | yes | — | no |
| `answer` | Answer or leave a note | no | no | yes |
| `cancel` | Stop a task | no | yes | yes |

`handoff` calls the planner and stores a draft in Maku; it writes nothing outside Maku. `start`
files a GitHub issue; `answer` can edit one; `cancel` with discard closes an issue and a pull
request and deletes a branch.

### 6. Progress (D9)

With a progress token: `handoff` sends "Planning…" when the planner call starts; `start` sends
"Waiting for your confirmation…" then "Filing…" then "Starting…"; `wait` keeps its own. Messages are
fixed strings.

### 7. The footer (D12)

The count is the caller's `inbox` count minus the task the block is about, read through the same
cached query `inbox` uses. A failure to count leaves the footer out and is not an error.

## Security

- **Untrusted text stays inert:** titles and agents' words reach a block only through `roomview`'s
  helpers. The catalogue's sentences and the agent's part are constants.
- **The agent's part cannot be forged by a task.** It is chosen from a fixed set by state; nothing
  an agent wrote is ever placed in a part addressed to the assistant.
- **Nothing new is exposed:** a block carries what `task` and `inbox` already return to the same
  caller, under the same permission checks.
- **Refusals leak less:** no identity provider name, no config key outside the "ask whoever runs
  Maku" form; the code is a closed label.
- **D7 does not weaken the form:** the command it prints runs the CLI's own confirmation
  ("File and start? [y/N]", `maku.go:1187`); the tool itself changes nothing. `--plan` reads a
  draft only for the person who made it, as `start` over MCP does.
- **Annotations are advisory and true.** No client's safety prompt is suppressed by a false hint.

## Observability

- `maku_mcp_*` (counted through `internal/mcpobs`) is unchanged; a refusal's code is already a
  bounded label there.
- One new label value set, no new family: the `outcome` label of the tool-call counter takes the
  block's state for everyday tools. States are the closed list above.
- No block text, title or sentence is logged or traced.

## Tests

- **`roomview/block_test.go`:** golden files, one per state and variant (with and without issue,
  need, cost, pull request, footer, mixed repositories, a title with Markdown in it, a title over
  80 characters), rewritten only with `-update-golden`.
- **`mcpwire`:** `BlockResult` yields the three parts with the right audiences; `isError` set.
- **`humanapi`, table-driven per tool:** the state chosen for each situation; `next` never present
  in the developer's part; the agent's part is one of the fixed set.
- **Refusals:** every code has a catalogue entry; no entry's text contains `human.` outside the
  "(setting: …)" form, nor "ZITADEL", "room" or "factory".
- **Vocabulary:** no golden contains the words "room" or "factory".
- **Annotations:** the `tools/list` golden carries the table above.
- **Allowed `ToolResult` callers:** the advanced tools only.
- **MCP conformance** (`task mcp:conformance`) still passes: audience annotations and tool
  annotations are in the revisions the broker serves.

## Slices

| # | Slice | Proves |
|---|---|---|
| 0 | Rebase and merge direct-MCP slice 4 (its own plan) | the four tools are on the broker |
| 1 | `roomview.Block`, `mcpwire.BlockResult`, goldens; `task` and `inbox` use them | two tools read well; the renderer is fixed |
| 2 | `handoff`, `start`, `wait`, `answer`, `cancel` use them; the relay stops rewriting `handoff` | the whole loop reads well |
| 3 | The refusal catalogue; rate limiting as a result | no code or key in a sentence |
| 4 | D7's blocks; `maku start --plan <id>` | a client without forms has a way forward |
| 5 | Titles, annotations, progress, the footer | Codex stops asking for reads; nothing is missed |

One pull request per slice. The plan is written after slice 0 merges, against merged code.

## Assumed, not put to the owner

- **A1.** `inbox` is a list block, not a table: a table collapses in narrow chat panes and reads
  badly aloud.
- **A2.** `handoff` is annotated closed-world although it spends money on a model call: the hint
  describes what the tool touches, and it touches only Maku.
- **A3.** Blocks are English. The agent's own line carries the developer's language.
- **A4.** Advanced tools keep JSON results and the word "room" in their names.
- **A5.** The 1,200-character cap and the 80-character title cut.

## Not in this spec

- Expected duration (rejected in Q8); it needs history by task size and a rule for thin data.
- Renaming CLI verbs, the web UI or the `factory/ready` label (the "subtraction" batch).
- MCP Apps, resource links, `outputSchema` on every tool.
- Approvals over MCP (direct-MCP D5 stands). A block that needs an approval links to the task page.
- Waking an idle session.

## Reader pages

- `website/content/docs/use/interfaces/cli.md`: what each answer looks like, with one example.
- `website/content/docs/reference/cli.md`: the tool table (seven tools, their titles), results as
  blocks, the commands a client without forms is given.
- `website/content/docs/reference/api.md`: the result's three parts, the state list, the codes.

## References

- [Coding-agent experience study](../reports/2026-12-16-coding-agent-experience-study.md)
- ADR 0059, the factory from your coding agent
- [Direct MCP connection: design](2026-12-03-direct-mcp-connection-design.md)
- MCP specification: content annotations, tool annotations, progress
