# Rules live in the repository: design

**Status:** design, from the grilling of 26 and 27 December 2026. **Order:** after "every run follows the merged `AGENTS.md`", before
[better defaults](2026-12-27-better-defaults-design.md) and [recommendations](2026-12-27-recommendations-design.md).
**Replaces:** [ADR-0063](../../../website/content/docs/decisions/0063-learning-taught-first.md), lessons kept by the broker.

Facts are as of `d764b906`, 2026-12-27.

## Conclusion first

Teaching stays one gesture. What it produces changes: a pull request that adds one line to the repository's `AGENTS.md`, instead of a row in
Maku's database. The lesson store, its recall, its page and the Learning entry go. Skills keep everything they do and move to a tab on the
repository page.

| Today | After |
|---|---|
| `/factory remember`, **Remember this** and `maku learning teach` store a lesson | The same three gestures open or extend one pull request |
| A lesson applies to the next run, with no review | A rule applies once a person merges it |
| Only Maku's runs see a lesson | Every run, and every local tool that reads `AGENTS.md` |
| Edit, vote, stop, resume, dormancy, codify | `git`: edit the line, or delete it |
| `/learning`, with Lessons and Skills tabs | A **Skills** tab on `/policies/<owner>/<name>` |

```mermaid
flowchart LR
  gh["/factory remember<br/>on GitHub"] --> check
  room["Remember this<br/>in a room"] --> check
  cli["maku learning teach"] --> check
  check["Factory: write access,<br/>secret and text checks"] --> pr["One open pull request<br/>maku/rules"]
  pr -->|a person merges| agents["AGENTS.md<br/>on the default branch"]
  agents --> runs["Every Maku run"]
  agents --> local["Claude Code, Cursor, Codex<br/>on a laptop"]
```

## Why

- **One place.** A rule in Maku's database is invisible to the coding tools the same team uses locally, and to a reader of the repository.
- **The review already exists.** Votes, dormancy and codify rebuild what a pull request and `git blame` give for free.
- **Less to run.** About 7,600 lines of code and tests exist for lessons.
- **What it costs.** A rule waits for a merge. That is the price of a rule that also binds everyone else's tools.

## Decisions

### L1. What a rule is

One line, 1 to 500 bytes, plain text. The checks of today stay and run in the factory, whatever the gesture: no heading, no HTML comment, no code
fence, no detected secret, and a refusal when the secret scanner is unavailable. Task class and path globs go: a rule that applies to charts says so in
its own words.

### L2. Where it is written

Under one heading that Maku owns, `## Rules taught in Maku`, at the end of the file when it is new:

```markdown
## Rules taught in Maku

- Run `task chart:check` before handoff when a chart changes. (#42)
- Bump the chart version in the same commit. (#57)
```

The number is the issue or pull request where the rule was taught. A rule taught from the CLI has none.

| The default branch has | The rule goes to |
|---|---|
| `AGENTS.md`, a regular file | `AGENTS.md` |
| No `AGENTS.md`, or a link, and `CLAUDE.md`, a regular file | `CLAUDE.md` |
| Neither | A new `AGENTS.md` |
| Only links | Nothing: refused, naming the link |

The second row matters: runs read `CLAUDE.md` only when there is no `AGENTS.md`. Creating one for a single rule would hide every other rule
from them.

When `AGENTS.md` and a regular `CLAUDE.md` both exist and `CLAUDE.md` has no `@AGENTS.md` line, the pull request says that Claude Code reads
`CLAUDE.md` only, and how to import the other file. It does not change `CLAUDE.md`.

### L3. The size limit

The section holds at most **2 KiB**, today's limit for recalled lessons. When a new rule does not fit, the same commit removes the oldest rules until it
does, and the pull request lists each one removed. Oldest first is the rule until recommendations measure which rules help (R12 of that spec).

Runs read the first 32 KiB of the file. A rule that would push the file past that is refused, with the size, rather than written where no run reads it.

### L4. One pull request at a time

Every rule of a repository goes to the branch `maku/rules`. While its pull request is open, a new rule adds a commit and a line to its description.
One pull request per rule would conflict with the next one, because they all change the same lines.

| State | What happens |
|---|---|
| No open pull request | A leftover `maku/rules` branch is deleted, a new one starts from the default branch, and a pull request opens |
| Open | One more commit, and the description gains the rule |
| The rule is already in the section, merged or proposed | Nothing is written. The answer names where it is |
| Someone else wrote the file meanwhile | Read again and try once more, then answer "retry in a moment" |

The factory opens this pull request and never merges it. `AGENTS.md` is a protected path already, so no policy merges it either.

The description lists each rule with its source link, each rule removed, and the note of L2. It never quotes a room.

### L5. Who may teach

Anyone with **write access** to the repository, on all three gestures. Today `/factory remember` also needs a place in the maintainers list, because
the lesson applied at once. A proposal needs a merge, and whoever has write access can open that pull request by hand.

`/factory remember` keeps its window: while the task runs, and 14 days after it ends. `/factory forget` answers once that a rule is
removed by editing the file, with its link.

### L6. What the person sees

| Where | Answer |
|---|---|
| GitHub | `Proposed in #57: "Run task chart:check…". Runs follow it once that pull request is merged.` |
| Room | The same sentence, in place, with a link |
| CLI | The same sentence and the URL; `--json` prints the result |
| Already there | `Already in AGENTS.md.` or `Already proposed in #57.` |

In the room, **Remember this** opens the text to edit and one button, **Propose the rule**. Under it: "Opens a pull request on owner/name, visible to
everyone who can read it." A room can be internal while its repository is public, so the person sees where the text goes before they send it.

The button shows on a person's message during a run, as today, for viewers with write access.

### L7. The path of a request

The factory does the work, because only it writes to GitHub. `/factory remember` is already read there. The room and the CLI reach it through the
broker, with the person's own token, on the route that opens a lesson's pull request today.

| Step | Room and CLI |
|---|---|
| `POST /api/rules` on the broker | `{repository, text, roomID?, seq?}`; checks the room is readable and on that repository |
| `POST /v1/rules` on the factory | `{repository, text, roomID?, seq?, ref?}`; checks write access again, then the text, then opens or extends the pull request |
| `GET /api/rooms/{id}/rules` on the broker | `{repository, canTeach}`: whether this viewer gets the button. It replaces `GET /api/rooms/{id}/lessons` |

`ref` is the room's issue number, which the broker reads from the task's facts: L2's `(#42)`. The factory builds the link to the room from its own
`roomsURL`, so no caller can put a link of their choice in the pull request.

Both answers carry `message`, the one sentence of L6, so the room, the CLI and GitHub never word it differently.

There is no switch to turn on. A repository whose GitHub App connection cannot write answers that, as codify does today.

### L8. What goes

| Area | Removed |
|---|---|
| Broker | Every `/api/lessons*` and `/v1/lessons*` route, recall, votes, dormancy, purge, `learning.enabled` |
| Factory | Recall in briefs, `Agent-Lessons` in new pull requests, the codify watcher, codify into steering notes |
| Start form, MCP and CLI | "Don't use lessons for this task", `without_recall`, `--without-lessons` |
| CLI | `maku learning list`, `show`, `edit`, `stop`, `resume`, `codify` |
| Skill requests | The optional `lessons: L-3 L-7` line |
| `Task` | `spec.learning`, `spec.skillRequest.lessons` |
| Metrics | `maku_learning_*` |
| Suggestions | The three rules that read lessons, and lessons as input to Find more |

Steering notes stay: they are files in the repository, for one class of task.

`maku learning teach`, `maku learning skills` and `maku learning skill` keep their names. Renaming them gains nothing for a reader.

A pull request made before the upgrade keeps its `Agent-Lessons` footer, and Maku keeps recognising it.

### L9. Skills on the repository page

A fourth tab, `/policies/<owner>/<name>?tab=skills`, holds today's Skills tab as it is: the list, use, stop, resume, one skill's detail, Find more, and the
three suggestions that do not need lessons (a repeated CI failure, a skill never loaded, a skill that does worse).

| Case | Behaviour |
|---|---|
| Policies are off, skills are on | The page opens with the Skills tab alone |
| Local mode, one operator | The same: the page's shell asks nothing of GitHub, each tab checks its own reads |
| One tab's data fails | That tab says so; the others work |
| Skills are off | No tab |

`/learning` and its links go to the matching tab when they name a repository, and to `/policies` otherwise. **Learning** leaves the navigation
and the phone's bottom bar. A room's skills line links to the tab, so an install without policies still reaches it.

### L10. The data

| Release | Change |
|---|---|
| N | The code stops reading and writing the lesson tables. They stay |
| N+1, a minor release later | A migration drops the six tables, their three functions and `handoff_starts.without_lessons` |

Dropping them in release N would break the old broker during the rollout, and a rollback after it.

Lessons are **not moved automatically**. The upgrade note gives the command to run before the upgrade, which prints the active ones as lines for
`AGENTS.md`. A person picks which deserve to bind everyone.

A leftover `learning.enabled` fails the chart's render with the upgrade note's address, as the last removed settings do.

Dismissed suggestions that cite a lesson stay in the database, unread.

## Not in this design

- Turning a rule into a linter or a test. It needs a run and a judgement; a person can ask for it as a task.
- Rules in a subfolder's `AGENTS.md`. Runs already follow those files; a person edits them.
- Rules for one class of task: that is a steering note.

## How we know it works

1. A rule taught on GitHub, in a room and from the CLI lands in one pull request, once each, also when a request is repeated.
2. After the merge, a run of each coding agent has the rule in its brief. Before it, none has.
3. In a repository with `CLAUDE.md` only, the rule goes there, and runs still get the rest of that file.
4. A secret, a heading or a 501-byte text is refused on all three gestures, with the reason.
5. Skills can be listed, stopped and resumed from the new tab, with policies on and off.
6. An install upgraded with lessons in its database starts, and rolls back.

## Decisions from the grilling

| # | Question | Answer |
|---|---|---|
| Q7 | What happens to lessons | Teaching opens a rule pull request; the store goes |
| Q15 | Where skills live | A tab on the repository page |
| Q19 | What stops `AGENTS.md` from growing | One section, 2 KiB, one in one out |
| Q26 | Which `AGENTS.md` a run follows | The merged one, for every coding agent |

Chosen while writing, not asked: L2's `CLAUDE.md` row, L3's 32 KiB refusal, one pull request at a time (L4), write access for `/factory remember` (L5),
and the names kept in the CLI (L8).

## Sources

- [AGENTS.md](https://agents.md), and [Claude Code's memory files](https://code.claude.com/docs/en/memory)
- Context files written by people beat generated ones and add over 20% to a run's cost: [arXiv 2602.11988](https://arxiv.org/abs/2602.11988)
