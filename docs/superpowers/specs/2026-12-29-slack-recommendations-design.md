# Recommendations in Slack: one question a day, and a line with no count

**Status:** design agreed with the owner on 29 December 2026. **From:** [the review of the whole feature](../reports/2026-12-29-recommendations-full-review.md), N10 to N12.
**Amends:** [recommendations](2026-12-27-recommendations-design.md), stage 3. **Plan:** [plan C](../plans/2026-12-29-slack-recommendations-plan.md).

**Last of three,** after [the repairs](2026-12-29-recommendations-repairs-design.md) (A) and [the Suggestions tab](2026-12-29-repository-suggestions-design.md) (B), which the weekly line links to.

## Goal

Slack asks where people already are, rarely, and says how to stop it. A channel learns that a repository has something open, and nothing about anyone's answers.

```text
acme/web: The pull request was closed without merging. Open in Maku
What went wrong?
[Off course] [Not really done] [Hard to review] [Something else] [Nothing]
[Close] [Stop asking]
Maku asks at most once a day. Nobody else sees your answer.
```

```text
acme/web has open suggestions for its maintainers. See them
```

## Decisions

| # | Decision | Instead of |
|---|---|---|
| D1 | The private message stays on by default, at most one a day for each person, with **Stop asking** | Off until turned on, or removed |
| D2 | **Stop asking** turns off the same switch as the web page | A switch of its own |
| D3 | The weekly line names repositories and links to their tab. No count, and nothing when nothing is open | Counts above a minimum, or no digest |

Chosen while writing, not asked:

- A task whose question the person already met on its page brings no message.
- Only a task **started from Slack** brings one. That is how it works today: the thread of any other task records no person. Its question waits on its page.
- The weekly line counts what Maku sees with nobody signed in: a sent fix still open, a setup check, and a skill for a check that keeps failing. A problem nobody has sent is private, so it is left out.

## Requirements

### SL1. The broker decides
The App asks before it sends. The broker says yes when the person started the task, the task went badly, their question is on, they were not asked about it, and 24 hours have passed since their last message. The yes and its record are
one database statement: two tasks that end together bring one message, and neither a restart nor a repeated delivery sends a second.

If Slack then refuses the message, the question still waits on the task's page, and the day is used.

### SL2. The page's words
Same reasons, same five answers, same order. A test compares them with the page's source. The tip links its source and the task.

### SL3. Every press answers

| Press | The message becomes |
|---|---|
| An answer with a tip | The tip, with **Add to my next task** and **Dismiss** |
| **Something else**, **Nothing** | Noted. |
| **Close** | Closed. |
| **Add to my next task** | It will be in your next request on *acme/web*. |
| **Dismiss** | Dismissed for 90 days on *acme/web*. |
| **Stop asking** | Maku will not ask you again. To change that, open System in Maku. |
| Any, when it fails | Unchanged, and the person alone reads "That was not saved. Try again." |

### SL4. A line, not a report (D3)
`adviceDigest` stays off by default, on Mondays at 09:00 UTC once enabled. One line for each repository with something open, linked to its tab. A repository that cannot be read is left out. When nothing could be posted, the next look
in the same minute tries again; once posted, never twice.

The broker answers the App yes or no for one repository. The counts leave the API, the store and the Slack App, so none can be posted by mistake.

### SL5. What the App may do, in writing (N12)
It acts for a linked, active person whom it names. The broker checks the App's token, the link and the repository, and not the press itself: Slack's signature is checked where the press arrives. Someone who steals that token could read
or give a linked person's answer, or turn their question off, on the repositories the App serves. Nothing here starts, approves or merges work. The security page and the Slack reference say this.

## Interfaces

| Route | Change |
|---|---|
| `POST /api/rooms/{id}/advice/dm?user=` | New, for a chat app: `{"ask": true, "why"}` or `{"ask": false}` |
| `PUT /api/advice/switches` | Each key is optional; a chat app may call it with `?user=` |
| `GET /api/advice/digest?repository=` | For a chat app only: `{"open": true}` or `{"open": false}` |
| Factory: `GET /v1/advice/fixes/state` | The chat app may read it on its repositories, and still cannot send |

**Database:** a migration adds `advice_prefs.dm_at`, the time of the last message.

## Not included

- Other chat apps. The rules are in the broker, so they would get them.
- A message for tasks started elsewhere.
- Routines and the other skill suggestions in the weekly line.

## Done when

1. Six tasks of one person ending together bring one message.
2. After **Stop asking**, `/system` shows the switch off, and no message comes.
3. A failed press leaves the buttons and tells the person.
4. The digest route returns one field, and refuses a person and a repository the App does not serve.
5. A week with nothing open posts nothing.
6. `task check` passes, and one run in a real Slack workspace confirms the message and the buttons.
