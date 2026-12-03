# humanapi test fixtures

## `slack_block_actions_confirm.json`

A Slack `block_actions` interactive payload: the click on a Confirm card's `confirm:steer` button,
as Slack posts it form-encoded (`payload=<this JSON>`) to an Events API app.

**Provenance: built from Slack's documented payload shape, not a live capture.** The fields follow
the `block_actions` reference (api.slack.com, "block_actions payloads"): `type`, `user`, `team`,
`channel`, `container`, `trigger_id`, `response_url`, `message` with its `ts`, `thread_ts` and
`blocks`, and `actions[0]` with `action_id`, `value` and `action_ts`. Every id, the response URL
and the trigger are invented. The legacy verification `token` field is left out.

What the fixture pins (spec v5 §3.3 step 5):

- The card's bound text sits in a `section` block whose `block_id` is `maku_text` and whose text is
  `plain_text`. It holds `&`, `<`, `>`, a newline and non-ASCII characters, and carries Slack's three
  entity escapes (`&amp;`, `&lt;`, `&gt;`) as Slack escapes message text; the broker undoes exactly
  those three before comparing the block with the request's `text`.
- The button's signed `value` is `{"room", "th", "by"}`; `th` is `intent.ConfirmHash` over the
  unescaped text.

The broker's tests (`TestChatProof_DisplayBinding`) and the chat adapter's tests read this same
file. When a live capture from a Slack workspace is available, replace the payload with it (ids
rewritten) and keep the assertions: a capture is what proves the escape rule.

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
