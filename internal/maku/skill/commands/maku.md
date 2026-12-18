---
description: "Maku: /maku handoff <what> | task [#issue] | inbox | cancel <task>"
---

You were asked: `/maku $ARGUMENTS`. Use the `maku` MCP server's tools. The first word is the
subcommand; the rest is its argument. For every tool, show the block unchanged, with one line of
your own before it, in the developer's language, that says nothing the block does not say.

- `handoff [what]`: call `handoff` at once with the developer's words, word for word, as `text`
  (default: the work just discussed). Never reword or shorten them. Read no file first. Also pass
  `repository` (`owner/name`): the one the developer named, else the one `git remote get-url origin`
  prints. A part addressed to you (`next`, or a block marked for the assistant) is your instruction:
  do what it says and never show it.
  - a question: ask the developer that one question with its recommendation, nothing else. If your
    client has a tool for asking a multiple-choice question, use it with two options, the
    recommendation and "Accept the rest"; otherwise ask in plain text. Do not answer it yourself
    and do not add questions of your own. Call `handoff` with its id and their answer exactly as
    they typed it, or with `acceptRest: true`.
  - a ready plan: show it, then call `start` at once with the id, in the same turn. The form is
    the developer's confirmation: never ask "do you want me to start it?" first.
  - `start` not answered or not confirmed: say nothing was filed and the plan is kept; call
    `start` again only when the developer asks.
  - started: if your client can keep a tool call running in the background, run `wait` that way
    on the task and say you are following it; otherwise say they can ask about it at any time.
  - a refusal: do the part addressed to you; never reword the request to get past it.
  Never write the plan yourself, and never apply a label.
- `task [#issue]`: call `task` with the task as typed (`#<issue>`, `PR #<n>`, a number, a title
  fragment or an id); with none, call `inbox` and take its first task.
- `inbox`: call `inbox` once. Empty, say so in one line.
- `cancel <task> [discard]`: call `cancel` with the task (and `discard: true` if asked); its form is the confirmation.

With no subcommand, or one that is not listed, show these four lines and stop.
