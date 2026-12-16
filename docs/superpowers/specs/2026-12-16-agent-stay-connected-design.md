# Stay connected: a Maku server that survives sign-out, and sign-in from inside the agent: design

**Status:** design; decisions D1 to D9 settled with the owner in a grilling on 2026-12-16
(Q-numbers refer to that session, recorded in the study report). **Scope:** `internal/maku`
(`mcp.go`, `auth.go`, `setup.go`, `doctor.go`, one new file for the sign-in flow),
`internal/maku/skill` (`skill.go`: legacy removal), `internal/mcpwire` (the server instructions
move here), `internal/app/maku.go` (help text), the reader pages on the CLI and on setup.
**Sources:** [the coding-agent experience study](../reports/2026-12-16-coding-agent-experience-study.md).
**Builds on, does not redo:** [`2026-12-03-direct-mcp-connection-design.md`](2026-12-03-direct-mcp-connection-design.md)
(the relay, the direct connection and its own sign-in). **Not here:** what a result says and how it
is shaped ([`2026-12-16-agent-speak-human-design.md`](2026-12-16-agent-speak-human-design.md));
Codex's config and its scrubbed environment ([`2026-12-16-codex-first-class-design.md`](2026-12-16-codex-first-class-design.md));
the skill's wording ([`2026-12-16-client-neutral-skill-design.md`](2026-12-16-client-neutral-skill-design.md)).

File and line references are as of `ffd02aeb`.

## Conclusion first

The bar for the whole batch (Q1): after one `maku setup`, a developer hands work off, answers,
starts, follows and gets the pull request without leaving their coding agent, an expired login
included. Today an expired login removes Maku from the agent until the developer finds a terminal
and restarts the client. Four rules close that:

1. **The server never fails to connect.** When the broker refuses the token or cannot be reached,
   `maku mcp` answers the handshake and the tool list itself. The reason is given on the first tool
   call, as a result the agent can relay.
2. **Sign-in happens where the developer is.** A tool call made while signed out starts the device
   sign-in and shows its link through the client's own URL prompt, which the model cannot alter. The
   call is retried once sign-in completes. A client with no URL prompt is told to run `maku login`,
   and the next call works with no restart.
3. **`maku setup` leaves one generation installed.** It removes the pre-rename `factory-handoff`
   skill and `/factory` command it once wrote, one line per removal.
4. **`maku doctor` sees what the agent sees.** It checks that the client has a `maku` server entry,
   that `gh` is signed in while `start` still files through it, and that no legacy install remains.

| Moment | Today | After |
|---|---|---|
| Client starts with an expired login | `initialize` is relayed with the token, fails as JSON-RPC `-32603`, and the client marks the server failed (`mcp.go:212`, `:304-305`) | the relay answers `initialize` itself; the server is connected and lists its tools |
| First tool call while signed out | none is possible: no tools are listed | a URL prompt with the sign-in link; after sign-in the call runs |
| Same, client without URL prompts | — | one block: "run `maku login` in a terminal, then ask again"; no restart |
| Broker unreachable at start | the server fails to connect; `mcp: 502: Bad Gateway` (`mcp.go:319-320`) | connected; the first call says Maku cannot be reached and what to try |
| A developer set up before the rename | two skills and two commands in the agent's list; the old skill names tools that no longer exist | `maku setup <client>` removes the old ones and says so |
| "Why is Maku not in my agent?" | `maku doctor` does not look at the client's configuration | doctor names the missing entry and the one command that adds it |

```mermaid
sequenceDiagram
  participant D as Developer
  participant C as Coding agent
  participant R as maku mcp (relay)
  participant I as Identity provider
  participant B as Broker
  C->>R: initialize
  R->>B: initialize + token
  B-->>R: 401
  R-->>C: initialize result (answered locally)
  C->>R: tools/call inbox
  R->>I: device authorization
  I-->>R: link, user code, device code
  R->>C: elicitation/create (mode url: link, code in the message)
  C->>D: "Open this link to sign in to Maku"
  D->>I: signs in
  R->>I: poll with the device code
  I-->>R: token
  R->>R: save the token file (0600)
  R->>B: tools/call inbox + token
  B-->>R: result
  R-->>C: result
```

## Evidence

| # | Finding | Where |
|---|---|---|
| E1 | `initialize` is relayed to the broker and its error is returned as a JSON-RPC error, so a client drops the server | `internal/maku/mcp.go:212`, `:295-306` |
| E2 | `tools/list` is relayed the same way: no token, no tools | `internal/maku/mcp.go:229-234` |
| E3 | The message promises "maku mcp reads the new token on the next call, with no restart", which cannot hold once the client has marked the server failed | `internal/maku/mcp.go:314` |
| E4 | Observed on 2026-12-16 in a Claude Code session: the `maku` server "failed to connect" with that exact text | the study report, "Observed" |
| E5 | The relay records whether the client declared URL prompts, and uses them only for the approval link | `internal/maku/mcp.go:207-210`, `internal/maku/roomwait.go:339-366` |
| E6 | `Login` prints the device code to a terminal writer; nothing else can start a sign-in | `internal/maku/auth.go:79-102` |
| E7 | A transport refusal reaches the model as `mcp: 502: Bad Gateway`; a disabled server as `mcp_off: … human.mcp.enabled` | `internal/maku/mcp.go:316-320`, `internal/maku/client.go:138-161` |
| E8 | `maku setup` never removes `factory-handoff` or `/factory`; on the author's machine both generations are installed under `~/.claude/skills`, `~/.claude/commands`, `~/.agents/skills` and `~/.config/opencode/commands` | `internal/maku/skill/skill.go` (no removal code); the study report |
| E9 | The old skill carries `metadata.maku-version`; the old command carries no version, only the description `The agent factory: /factory handoff …` | the installed files; `git show c777f96a` |
| E10 | `maku doctor` checks neither the client's server entry nor `gh` | `internal/maku/doctor.go` |

## Decisions

| # | Decision | Rejected |
|---|---|---|
| D1 | Sign-in recovery is an in-agent step. "Run X in a terminal" is a defect unless the client cannot show a URL prompt (Q1). | Better messages only, with the terminal as the normal path |
| D2 | The relay answers `initialize` itself whenever the broker's answer is an error of any kind: no token, an expired or refused one, a transport failure, a server that is turned off. It never returns a JSON-RPC error to `initialize`. | Failing at connect; answering locally only for token errors (a 502 at startup has the same effect on the client) |
| D3 | The relay answers `tools/list` from the last list the broker gave it, kept in a file beside the capabilities record. With no such file it lists the everyday tools by name with an open input schema, so a call can still start the sign-in. | An empty list (nothing to call, so no way back in); embedding the broker's full tool entries in the relay |
| D4 | A tool call that fails for want of a valid token starts the device sign-in, when the client declared URL prompts. The link is `verification_uri_complete`, sent as a URL-mode elicitation; the user code is in its message. The link is never placed in a tool result (Q2). | The link and code as result text, which a manipulated model could replace |
| D5 | The gate for the sign-in prompt is the capability the client declared, not the protocol version it negotiated. | Reusing the approval link's gate (`r.urls && r.version == urlMode`): Codex speaks `2025-06-18` by default and would never be prompted |
| D6 | The call waits up to 45 s for the sign-in, then runs once. Past 45 s it returns a "sign-in is still open" block; the relay keeps polling until the device code expires, and the next call uses the new token. | Blocking until the code expires (ten minutes or more, past every client's tool timeout) |
| D7 | One device authorization at a time. A second call while one is pending sends no second prompt. A declined prompt leaves the authorization pending; no new prompt is sent until it expires. | A prompt per call (a retrying model would flood the developer) |
| D8 | `maku setup <client>` removes, in that client's skill and command directories and at the scope it is run for: the `factory-handoff` skill whose `SKILL.md` names itself `factory-handoff` and carries Maku's version key, and the `factory.md` command whose description is Maku's. It prints one line per removal, removes only the files Maku shipped, and leaves anything else in place with a note (Q9). | Asking before each removal; reporting only |
| D9 | `maku doctor --client <c>` adds three checks: the client has a `maku` server entry; `gh auth status` succeeds, for as long as `start` files through `gh`; no legacy skill or command remains in that client's directories. Each failing check prints its one fix. | A separate `maku doctor agents` verb |

## Facts this design rests on

- The relay forwards each JSON-RPC message to the broker's `POST /mcp` with a bearer token read per
  call (`mcp.go:333-336`, `auth.go:237`). The plan verifies that the broker keeps no session between
  `initialize` and a later call, so that a relay that answered `initialize` itself can still forward
  the calls that follow. If it does keep one, the relay sends the client's own `initialize` to the
  broker before the first forwarded call.
- `oauth2.Config.DeviceAuth` returns `VerificationURI`, `VerificationURIComplete`, `UserCode`,
  `DeviceCode` and an expiry; `DeviceAccessToken` polls at the server's interval.
- The token file is written `0600` and holds a refresh token (`config.go:149`). `SharedToken`
  serialises refreshes within one process (`auth.go:237`).
- Claude Code and OpenCode declare URL-mode elicitation. Codex's source declares an elicitation
  capability and speaks `2025-06-18` unless a feature flag is on (`codex-rs/rmcp-client/src/protocol_mode.rs`
  at `3cf6869`). Whether Codex renders a URL prompt under that version is not known; the Codex
  acceptance run measures it ([Codex spec](2026-12-16-codex-first-class-design.md), D9). If it does
  not, Codex gets the terminal line and the gap is recorded against the bar.
- The server instructions are a constant in `internal/humanapi/mcp.go:55-60`. `internal/maku` must
  not import `internal/humanapi`; both already import `internal/mcpwire`.

## The changes

### 1. A handshake that cannot fail (D2, D3)

`Relay.handle`, `initialize` case: record the client's capabilities as today, relay, and on any
error answer with a local result instead of `r.reply(m, nil, err)`:

```json
{
  "protocolVersion": "<the client's, when it is one the relay knows; else 2025-06-18>",
  "capabilities": {"tools": {"listChanged": true}},
  "serverInfo": {"name": "maku", "version": "<version.Version>"},
  "instructions": "<mcpwire.Instructions>"
}
```

- The error is kept on the relay (`r.offline`, under `r.mu`) as a typed cause: `signedOut`,
  `unreachable`, `turnedOff`, `wrongToken`. The first tool call reports it.
- `listChanged: true` appears only in this local answer. After a successful sign-in, or the first
  forwarded call that succeeds, the relay sends `notifications/tools/list_changed` once, so a client
  that honours it replaces a stale or stub list.
- `mcpInstructions` moves from `internal/humanapi/mcp.go` to `internal/mcpwire` as
  `mcpwire.Instructions`; the broker reads it from there. One text, two servers.

`tools/list`: on success, write the merged result (after `withLocalTools`) to
`<state dir>/tools-<advanced|default>.json`, atomically, `0600`. On error, serve that file. With no
file, serve the everyday tool names in `sixTools` order, each with the one-line description from a
small table in the relay and `{"type":"object"}` as its input schema. `prompts/list` answers an
empty list while offline.

### 2. Sign-in from a tool call (D4 to D7)

A new file, `internal/maku/signin.go`, owns one type:

```go
// signIn is the relay's one pending device authorization: started by a tool call that found no
// valid token, shown through the client's URL prompt, finished in the background.
type signIn struct {
    mu      sync.Mutex
    pending *deviceFlow // nil when none is open
}
```

On `tools/call`, when `relay` returns `errToken` or a 401 with no reason:

1. If the client declared no URL prompt: return the `signed_out_terminal` block. Stop.
2. If no authorization is pending: call `oauthConfig` and `DeviceAuth` (the code `Login` uses,
   split out so both share it). Refuse a link that is not `https` (`authn.HTTPSEndpoint`). Start one
   goroutine, owned by the relay's `WaitGroup` and stopped by its context, that calls
   `DeviceAccessToken`, saves the token with the writer `maku login` uses, and closes a `done`
   channel. Send `elicitation/create` with `mode: "url"`, the complete link, and the message
   `Sign in to Maku. Your code is ABCD-EFGH: check that the page shows the same one.`
3. Wait on `done`, the call's context, and a 45 s timer (`r.after`, the relay's injectable clock).
   - `done` with a token: forward the original call once and return its result.
   - `done` with an error: return the `signin_failed` block, clear `pending`.
   - timer: return the `signin_pending` block. The goroutine continues.
   - context cancelled: return nothing more; the goroutine continues.
4. The answer to the elicitation itself is not waited on and changes nothing, as with the approval
   link (`roomwait.go:335-337`).

### 3. What the developer reads

These are the only results this spec adds. Each is a tool result with `isError: true`, a text block
for the developer and `structuredContent` with `code` and, where there is one, `next`. Their final
shape (the assistant-only block) is the Speak human spec's; until that lands they are plain text
blocks.

| Code | Block |
|---|---|
| `signed_out` | (no result: the URL prompt is the message, and the call returns its real result or one of the two below) |
| `signin_pending` | **Waiting for you to sign in to Maku.** Finish in the page that opened, then ask again. |
| `signin_failed` | **Sign-in to Maku did not complete.** Ask again to get a new link. |
| `signed_out_terminal` | **You are signed out of Maku.** Run `maku login` in a terminal, then ask again. No restart is needed. |
| `unreachable` | **Maku cannot be reached right now.** Try again in a moment. If it keeps failing, `maku doctor` says why. |
| `turned_off` | **Maku's tools are turned off on this deployment.** Ask whoever runs Maku to turn them on (setting: `human.mcp.enabled`). |
| `wrong_token` | **This login cannot use Maku's tools.** Run `maku login` in a terminal to sign in again. |

`explainRelay` (`mcp.go:309-323`) is replaced by a function from the typed cause to one of these.

### 4. One generation installed (D8)

`skill.RemoveLegacy(skillDir, commandDir string) (removed, kept []string, err error)`:

- **Skill:** `skillDir/factory-handoff/SKILL.md` is Maku's when its front matter has
  `name: factory-handoff` and `metadata.maku-version` or `metadata.roomctl-version`. Then remove
  `SKILL.md` and `references/issue-template.md`, then `references/` and `factory-handoff/` when
  empty. Any other file in the tree is left and returned in `kept`.
- **Command:** `commandDir/factory.md` is Maku's when its front matter `description` starts with
  `The agent factory: /factory `. Remove it.
- A symlink anywhere on the path is never followed or removed; it is returned in `kept`.
- A file that fails the marker test is returned in `kept`.

`Setup` calls it after installing the current skill, for the directories it just wrote to (user
scope, or project scope under `--project`), and prints `removed <path>` or
`left <path>: not written by maku`. `--print` lists what would be removed and removes nothing.

Maku keeps no record of the text it shipped in past releases, so a `SKILL.md` that a developer
edited but that still carries the marker is removed. The output line names every removed path.

### 5. Doctor sees what the agent sees (D9)

Three checks in `maku doctor --client <c>`, each a row in the existing report:

| Check | How | Fix printed |
|---|---|---|
| server entry | the config file `Agent` already names for snippets (`setup.go:73-113`), parsed for a `maku` key. The plan found no client listing command grounded in the repository, so none is called | `maku setup <c>` |
| `gh` | `gh auth status`, exit code only | `gh auth login` |
| legacy install | `skill.RemoveLegacy` in a dry mode over that client's directories | `maku setup <c>` |

The `gh` row is removed by the direct-MCP slice that takes `start` off the relay.

## Security

- **The token never reaches the model.** The relay saves it to the token file and uses it for its
  own calls. The device code (the secret half of the grant) stays in the relay's memory.
- **The link reaches the developer without passing through the model.** A URL-mode elicitation is
  rendered by the client. The user code is not a secret: it is shown so the developer can compare it
  with the page, which is the grant's own defence against a link they did not ask for.
- **The link comes from the configured issuer's device endpoint over TLS** and must be `https`. No
  part of a tool argument or a broker response is used to build it.
- **One pending authorization, bounded:** one goroutine, stopped by the relay's context and by the
  device code's expiry. A retrying model cannot open a second one or cause a second prompt.
- **Nothing new is logged:** the relay logs the cause code and never the user code, the device code,
  the link or a token.
- **Removal is bounded to Maku's own files:** two fixed names under a directory `setup` resolved,
  each proven by its front matter, never through a symlink.

## Observability

The relay serves no metrics. It logs, at info, one line per transition with the cause code only:
`offline` (with `cause`), `signin started`, `signin done`, `signin failed`. The capabilities record
(`capabilities.go`) gains nothing.

## Tests

- **`mcp_test.go`, table-driven:** `initialize` with the broker returning 401, 404, 502 and a
  transport error each yields a result, never an error; the result carries the instructions and
  `listChanged: true`.
- **`tools/list` offline:** serves the saved list when present, the stub list when absent; `--advanced`
  reads its own file.
- **`signin_test.go`**, with an `httptest` device and token endpoint and the relay's fake clock:
  - a call while signed out sends exactly one `elicitation/create` with `mode: "url"` and the
    complete link, and returns the forwarded result once the token endpoint grants;
  - two concurrent calls send one prompt;
  - the 45 s timer yields `signin_pending`, and a later call succeeds without a prompt;
  - a client without URL prompts gets `signed_out_terminal` and no device authorization is started;
  - a link that is not `https` is refused;
  - no log line or result contains the device code or the token.
- **`skill_test.go`:** `RemoveLegacy` removes a marked skill and command, keeps an unmarked
  `SKILL.md`, keeps an extra file and the directory that holds it, and refuses a symlink.
- **`setup_test.go`:** the golden output for each client gains the removal lines; `--print` removes
  nothing.
- **`doctor_test.go`:** each of the three checks, passing and failing, with its fix line.

## Slices

| # | Slice | Proves |
|---|---|---|
| 1 | The handshake cannot fail; typed causes; the offline tool list | a client started with an expired login lists Maku's tools |
| 2 | Sign-in from a tool call | the loop recovers inside Claude Code and OpenCode with no terminal |
| 3 | Legacy removal in `maku setup` | one skill and one command in the agent's list |
| 4 | The three doctor checks | "why is Maku not in my agent" has a one-command answer |

Each slice is one pull request. Slices 1 and 3 are independent; 2 needs 1; 4 needs 3.

## Assumed, not put to the owner

- **A1.** The 45 s wait. It sits under the 50 s bounded wait the direct-MCP spec fixed (D7 there) and
  under the lowest tool timeout any client is documented to have had (60 s).
- **A2.** The approval link keeps its own gate (`r.version == urlMode`). Aligning it with D5 is a
  follow-up, once the Codex run shows how Codex treats a URL prompt.
- **A3.** A `SKILL.md` edited by the developer but still carrying Maku's marker is removed (section
  4). The owner's answer to Q9 asked that edited files be left; without a record of shipped text
  that cannot be told apart, and the output names every removed path.
- **A4.** The stub tool list (D3) uses an open input schema. A call made with wrong arguments still
  reaches the sign-in, and the broker validates once the call is forwarded.

## Not in this spec

- The direct connection's sign-in: the client does it, by OAuth, as the direct-MCP spec says.
- A sign-in link as result text for clients without URL prompts (rejected in Q2).
- Waking an idle session when a task needs the developer.
- Removing legacy MCP entries named `factory`: `setup` already rewrites them (`setup.go:327-399`).
- Cleaning up clients other than the one `setup` is run for; doctor reports them.

## Reader pages

- `website/content/docs/reference/cli.md`: `maku mcp` (stays connected, signs in from the agent),
  `maku setup` (removes the old skill and command), `maku doctor` (three more checks).
- `website/content/docs/use/interfaces/cli.md`: what the developer sees when their login expires.

## References

- [Coding-agent experience study](../reports/2026-12-16-coding-agent-experience-study.md)
- [Direct MCP connection: design](2026-12-03-direct-mcp-connection-design.md)
- RFC 8628, OAuth 2.0 Device Authorization Grant, sections 3.3 and 5.4
- MCP specification, elicitation, URL mode
