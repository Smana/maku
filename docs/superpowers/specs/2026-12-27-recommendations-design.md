# Recommendations: design

**Status:** design, from the grilling of 26 and 27 December 2026. **Build:** from April 2027, after the pause on new areas, or sooner if an adopter
asks. **Order:** after [rules live in the repository](2026-12-27-rules-live-in-the-repository-design.md) and
[better defaults](2026-12-27-better-defaults-design.md), which it relies on.
**Amended by:** [stage 1 fixes](2026-12-28-recommendations-fixes-design.md), 28 December 2026; then, on 29 December, [the repairs](2026-12-29-recommendations-repairs-design.md),
[the Suggestions tab](2026-12-29-repository-suggestions-design.md) and [Slack](2026-12-29-slack-recommendations-design.md).

Facts are as of `d764b906`, 2026-12-27.

## Conclusion first

When a task goes badly for the person who asked for it, Maku asks them one optional question, then offers one thing to try next time. That is the whole
visible feature: **one line at the end of a bad task, one line when the next one starts, and a bell with the history.** It is a bonus beside Maku's main
work, and it takes that much room.

```text
What went wrong?  [Off course] [Not really done] [Hard to review] [Something else]  ✕
→ Next time, add an acceptance check: a command that must pass.  [Add to my next task] [Dismiss]
```

It is built in three stages. Each needs the owner's go, and the second also needs numbers from the first.

| Stage | What it adds | For whom |
|---|---|---|
| 1 | Signals, the question, tips from a built-in catalogue, the line at the start, the bell | The developer |
| 2 | Fixes to the repository, sent to maintainers; before and after; a day-one check; trusted skills | The team |
| 3 | The question in Slack, a digest, the optional model pass, a link to public skills | Both |

```mermaid
flowchart TD
  end1["A task ends"] --> redo{"Did someone<br/>redo work?"}
  redo -->|no| nothing["Nothing is shown"]
  redo -->|yes| ask["What went wrong?<br/>one optional tap"]
  end1 -->|"stopped on budget, or stuck"| known["Maku knows why"]
  ask --> cat["Catalogue"]
  known --> cat
  cat --> tip["A tip for the next task<br/>1 task is enough"]
  cat -.->|stage 2| fix["A fix for the repository<br/>3 tasks in 30 days"]
  tip --> start["One line at the next start"]
  tip --> bell["Bell: open and history"]
  fix -.-> maint["The developer sends it,<br/>a maintainer decides"]
```

## The frustrations it starts from

From surveys of developers who use coding agents, not from Maku's own signals:

| Frustration | How common | Name here |
|---|---|---|
| It misread the task (65%), overcomplicated it (54%), changed more than asked (51%) | [203 developers, 2026](https://arxiv.org/abs/2611.10058) | `off_course` |
| Almost right (66%); "done" with missing or broken parts (41%) | [Stack Overflow 2025](https://survey.stackoverflow.co/2025/ai), [2026](https://arxiv.org/abs/2611.10058) | `not_done` |
| Large changes are hard to check (55%); review is the bottleneck (45%) | [2026](https://arxiv.org/abs/2611.10058), [LeadDev 2026](https://leaddev.com/wp-content/uploads/2026/11/FINALL-AI-Code-Review-Report-2026.pdf) | `hard_to_review` |
| It hit a usage limit mid-task (39%) | [2026](https://arxiv.org/abs/2611.10058) | `stopped` |

## Stage 1: tips for the developer

### R1. When Maku asks

Once, when a task ends, and only if someone had to redo work:

| Signal | Where it is read |
|---|---|
| The pull request was closed without merging | The task's facts |
| A person asked for changes | A run started by a person's review |
| A person pushed their own commits before the merge | A new yes or no in the task's facts. "Update branch" also counts as one, because GitHub does not tell them apart |
| People stepped in at least twice during one run | The room's log |

It does not ask when the task stopped on its budget, stalled or got stuck: that is `stopped`, and the reason is known. It does not ask about dependency
updates and routines, which nobody wrote. A good task shows nothing.

Nothing runs in the background: the task is judged when the person who started it opens its room. Someone who only looks at GitHub sees nothing in
stage 1.

### R2. Who is asked

One person: the one who started the task. In order: the room's owner when it is a person, the person who added the label, the issue's author. An
App is never the answer, so a task started from the web or MCP goes to its room's owner rather than to the App that filed the issue. If nobody matches,
nobody is asked.

### R3. The question

Four answers and a close button. The answer can be changed until the room is deleted via a quiet `Change` link beside the offered tip, the kept
confirmation, or `"Noted."` (shown after `Something else`). The question itself disappears once answered or closed; closing it removes the line for good.

`Something else` gives no tip, only `"Noted."` and `Change`. There is no text field: what people type would need redaction and reading, and the four
answers are what the catalogue can act on.

### R4. The catalogue

One YAML file per entry, in `internal/advice/catalogue/`, compiled into the broker:

```yaml
id: acceptance-check
pain: not_done
when: no_acceptance_check
line: "Next time, add an acceptance check: a command that must pass."
insert: "Acceptance check: "
source: https://maku.build/docs/use/workflow/writing-a-good-task/
```

| Field | Rule |
|---|---|
| `pain` | One of the four names above |
| `when` | One of a closed list of conditions, each a small tested function over the task's facts: `always`, `no_acceptance_check`, `no_scope`, `large_change` (more than 10 files) |
| `line` | At most 120 characters, plain text |
| `insert` | Optional. What **Add** puts at the end of the next request, for the person to complete |
| `source` | Required: a documentation page or a study |

The first set:

| Entry | Pain | When | Line |
|---|---|---|---|
| `scope` | `off_course` | No scope | Next time, say what to leave alone: a path or a feature. |
| `plan-first` | `off_course` | More than 10 files | Next time, ask for a plan first: add the `plan-first` label. |
| `one-outcome` | `off_course` | Always | Next time, describe one result, and how you would see it. |
| `acceptance-check` | `not_done` | No acceptance check | Next time, add an acceptance check: a command that must pass. |
| `edge-case` | `not_done` | Always | Next time, name the case that was missed as a second check. |
| `split` | `hard_to_review` | More than 10 files | Next time, hand over one part at a time. |
| `why` | `hard_to_review` | Always | Next time, say which decision you want explained in the pull request. |
| `smaller` | `stopped` | Always | Next time, narrow it: one file or one behaviour. |

For a pain, the first entry in file order whose condition holds and that the person has not dismissed for that repository. One tip per task.

Anyone can propose an entry by pull request. A test checks every file: fields, lengths, conditions and the source. An install turns entries
off by id. It cannot add its own in this version; entries are data, and the loader accepts an optional overlay `fs.FS` (`CatalogueFrom`) so a
mounted Kubernetes `ConfigMap` can be layered on in a future release without changing the data model.

### R5. The line in the room

Under the outcome of an ended room, for the person asked only. After the answer, the tip takes the question's place, with a quiet `Change` link
beside it (and beside the kept confirmation, or `"Noted."` after `Something else`). For `stopped`, the tip shows without a question and without
`Change`, and reading the room writes no row until the person clicks **Add to my next task** or **Dismiss**.

- **Add to my next task** keeps the tip for the next start on that repository.
- **Dismiss** ends it for that repository.

### R6. The line at the start

On the next task for the same repository, one line where the plan is shown: the web form, `maku start` and the MCP start form.

```text
Last time this went off course. Say what to leave alone.  [Add] ✕
```

**Add** puts the entry's `insert` at the end of the request, in the web form (with no leading newline when the field is empty). A kept tip with an
`insert` is prefilled only when its repository matches the form's currently selected repository — re-checked if the person switches repository while
the request is still empty and untouched. It never overwrites the chosen repository, and it is marked `used` only when the request is submitted (or
when **Add** is clicked on the plan card), not when the form opens. In the terminal and MCP the line is text only.

### R7. What keeps it quiet

| Rule | Value |
|---|---|
| A tip shows at the start | Once (a kept tip clears `kept` when shown, so tips without `insert` never repeat forever). Shown again only if the same pain comes back |
| Ignored twice | It stays in the bell only |
| Never above | A "needs you" item, an error or the task's own outcome |
| Each person can turn off | The question, and the line at the start (on `/system` always, and at the bottom of the bell once visible) |
| An install can turn off | Everything: `human.recommendations.enabled: false` |

It is on by default: the catalogue uses no model and no tokens.

### R8. The bell

An icon in the header, next to the theme button, hidden until the person has at least one tip (`tips.length > 0`). When visible, it shows a small
dot while any open tip has not been seen; opening the panel marks open tips `seen` (independent of `fresh`, which governs start-form frequency), so
the dot clears immediately without extending the 90-day retention clock. No number: nothing in it is urgent. It opens a panel with **Open** and
**History**, grouped by repository, each row with its line, its task and what the person did. The two switches of R7 are at the bottom of the panel
and also always available on `/system` so a person can turn recommendations off before ever seeing a tip.

On a phone it is in the **More** menu (likewise hidden until at least one tip exists). It has no page and no navigation entry.

### R9. Privacy

| Data | Who sees it | Deleted |
|---|---|---|
| The answer | The person who gave it | With the room, 90 days after it closes by default |
| Tips, and what they did with them | The same person | 90 days after their last change. A dismissed tip forgets its task at once, and can come back after 90 days |
| Switches | The same person | Never; they hold nothing else |

Maku offers no list, export or metric per person. The API answers for the caller only and takes no name. The GitHub comment says nothing about the
question. Database rows are kept apart by the handlers, as follows and mentions are today: an operator with database access can read them, and the
documentation says so.

### R10. What is measured

Three counters without repository or person: questions asked, answers by kind, tips by entry and result (`offered`, `shown`, `kept`, `used`,
`dismissed`). `offered` fires once when a new or re-opened tip occurrence is stored (`OfferTip` returns `changed = true`); `shown` fires when a tip
appears at start. They answer the only question that matters before stage 2:

```promql
sum(increase(maku_rooms_advice_answers_total{answer!="closed"}[30d])) / sum(increase(maku_rooms_advice_questions_total[30d]))
sum(increase(maku_rooms_advice_tips_total{result="used"}[30d])) / sum(increase(maku_rooms_advice_tips_total{result="offered"}[30d]))
```

> Over 30 days of real use, did a quarter of the questions get an answer, and were a third of the offered tips used?
> And was at most one answer in ten "Nothing" (`fine`)?

If not, stage 2 does not start, and stage 1 is reconsidered.

## Stage 2: fixes for the repository

Planned after stage 1's numbers. The decisions below are taken; the details wait for what stage 1 teaches.

### R11. A fix, sent on

When the same pain comes from three tasks within 30 days, the catalogue can propose a change to the repository: a rule in `AGENTS.md`, declared
checks, an issue template that asks for an acceptance check, a larger budget. Anyone whose task was one of the three sees it, with one button, **Send to
maintainers**.

| Kind | Becomes |
|---|---|
| A rule | The rules pull request, as if it had been taught |
| Anything else | An issue without the label that starts work |

Both say how many tasks were affected and link them. Neither says who was asked, who answered or who sent it: Maku's App files it, without its usual
"filed by" line. A maintainer decides where they already work.

With three tasks from one person, a teammate can guess. The number and the links are the evidence a maintainer needs, so this stays, and the button
says it.

### R12. Did it help?

Thirty days after a fix merges, the bell shows how often the pain came back, against the thirty days before: "Off course: 5 of 14 tasks before, 2 of 11
after." Counts, not percentages. It says "no change" when there is none. A rule that did not help is the first one replaced when the section in
`AGENTS.md` is full.

### R13. Day one

A repository with no finished task gets a short check instead: no `AGENTS.md`, no declared checks, no issue template that asks for an acceptance check.
Maintainers see it in the bell, once. It shares its rules with `maku repo check`.

### R14. Skills

When a repository on the maintainer's trusted list has a skill for a recurring pain or for the stack, the fix is a pull request that imports it unchanged,
pinned to a commit and scanned by SkillSpector before a person merges. This needs `skill: import`, which is reserved and not built.

The suggestions on the Skills tab today move to the bell for maintainers.

## Stage 3: more places

- **Slack.** The question as a direct message to the person who started the task, with the same four buttons.
- **A digest** for maintainers, weekly by default, off until a maintainer turns it on.
- **The model pass**, off by default and scheduled. It turns corrections that people keep repeating into one proposed rule. It reads only what
  people with write access wrote about the work: change requests, review comments and notes during a run, with secrets redacted. Never the agent's
  transcript, code or tool output.
- **Public skills.** One link, "Browse public Terraform skills on GitHub", to a ready-made GitHub search in the person's own browser. Maku runs no
  search and shows no outside text.

## Where it lives

| Part | Place |
|---|---|
| Signals, catalogue, choice of a tip | `internal/advice`, new: pure functions over a room's facts, no Kubernetes, no model |
| Answers, tips, switches | Three tables in the broker's database |
| Routes | `internal/humanapi`, under `/api/advice` |
| The new facts | `pr.humanCommits`, `pr.changedFiles`, `request.scope` and `request.acceptance`, sent by the factory when a pull request ends. Never the request's text |
| Page | `web/src/advice.ts` (room and start lines), `web/src/bell.ts`, `web/src/settings.ts` (the two switches before the bell appears) |

`internal/skillrec` stays as it is in stage 1. Its suggestions are about skills and for maintainers, and stage 2 decides how the two meet.

The broker refuses a fact it does not know, so it is upgraded before the factory. That is today's order.

## Not in this design

- A popup, and a page in the navigation.
- Ratings on good tasks.
- Grouping by project. The bell groups by repository.
- Entries from an install or from a repository.
- Advice about local sessions of Claude Code or Cursor. Maku does not see them.

## How we know stage 1 works

1. Each signal of R1 brings the question once. A merged task with no human change brings nothing. A task stopped on its budget brings a tip and no
   question.
2. A teammate opening the same room sees neither the question nor the tip, and the API gives them nothing, whoever they ask about.
3. A tip kept in the room is prefilled (with no leading newline) when the selected repository matches, never overwrites the chosen repository, and
   is marked `used` only on submit (or **Add**), not on form open. A kept tip shown at start clears `kept` and does not repeat. Dismissed, it never
   comes back for that repository.
4. The room page, the start form and the header look the same as today for someone with no tips — the bell stays hidden until there is at least one
   tip, and the two switches are always reachable on `/system`.
5. Turned off by the install, no table is written and no icon is shown.
6. The 30-day numbers of R10 can be read from the metrics.

## Decisions from the grilling

| # | Question | Answer |
|---|---|---|
| Q1 | Whose frustration first | The developer who hands over work |
| Q2 | Which pains | All four |
| Q3 | How Maku learns of it | Infer, then one optional tap |
| Q4 | A pain that needs a maintainer | The developer sends it, the maintainer decides |
| Q5, Q24 | When it is shown | In the room, at the next start, and in the bell. No popup; the digest is off by default |
| Q6 | Where fixes come from | A built-in catalogue, and an optional model pass |
| Q8 | What keeps it quiet | Shown once, then quiet |
| Q9 | A repository with no history | A short readiness check |
| Q10, Q30 | Where skills come from | The trusted list; public ones as one link to a search |
| Q11 | Who sees a struggle | Only that person; others see counts |
| Q12 | Who adds entries | Maku's repository; an install turns entries off |
| Q13 | How much evidence | One task for a tip, three for a repository change |
| Q14, Q25 | When, and in what order | From April, in three stages |
| Q16 | Where it asks | The room, then Slack. Never on GitHub |
| Q17 | What the model pass reads | What people wrote about the work |
| Q18 | How it proves itself | The same pain, before and after |
| Q23 | Where the history lives | A bell in the header |
| Q29 | After which tasks | When someone had to redo work |

Said during the grilling, and the reason for R7 and R8: "the reco is a bonus and shouldn't take too much place in the UI compared to the main maku's
features."

Chosen while writing, not asked: no text field (R3), the first eight entries (R4), 10 files as a large change (R4), and no "filed by" line on a fix (R11).

## Sources

- Frustration shows in what developers write about 13 times more than in ratings: [arXiv 2509.18361](https://arxiv.org/abs/2509.18361)
- The same findings were fixed about 0% of the time as a list, and over 70% when shown during review:
  [Facebook, CACM 2019](https://6826.csail.mit.edu/2020/papers/facebook-infer-cacm.pdf)
- Rules written by people beat generated ones: [arXiv 2602.11988](https://arxiv.org/abs/2602.11988)
- Curated skills raise success by 16.6 points: [arXiv 2602.12670](https://arxiv.org/abs/2602.12670). 157 malicious skills in two registries:
  [arXiv 2602.06547](https://arxiv.org/abs/2602.06547)
- [GitHub's code search limits](https://docs.github.com/en/rest/search/search)
