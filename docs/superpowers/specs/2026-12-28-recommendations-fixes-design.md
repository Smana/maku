# Recommendations stage 1: fixes

**Status:** design agreed with the owner on 28 December 2026 (Q1 to Q8). Built in #1198 and #1204. **Amends:** [recommendations](2026-12-27-recommendations-design.md), R1, R3 to R8 and R10.
**From:** [the review](../reports/2026-12-28-recommendations-review.md); F1 to F12 are its findings. **Lands in:** #1190 and #1191, before they merge.

## Goal

Every press does what it says, and the 30-day numbers can be trusted. No new surface: still one line, one question, one bell.

```text
After the task   The pull request was closed without merging. What went wrong?
                 [Off course] [Not really done] [Hard to review] [Something else] [Nothing] ✕

Then             Next time, say what to leave alone: a path or a feature. Source ↗
                 [Add to my next task] [Dismiss] [Change]

At the start,    Last time this went off course. Say what to leave alone: a path or a feature.
before Plan      [Add] ✕
```

## Decisions

| # | Decision | Instead of | From |
|---|---|---|---|
| D1 | All the fixes go into #1190 and #1191 | Only the blockers, or merging first | Q1 |
| D2 | A fifth answer, **Nothing** | Reading ✕ as "nothing was wrong" | Q2 |
| D3 | Handed-back work asks, red checks included | Leaving red checks out | Q3 |
| D4 | All eight tips have words to add | A second kind of button for three of them | Q4 |
| D5 | The tip shows before **Plan** | Beside the plan, which means planning twice | Q5 |
| D6 | ✕ at the start only hides | Dismissing for 90 days | Q6 |
| D7 | One sentence of reason, a source link, "Only you see these." | The question alone | Q7 |
| D8 | At most one answer in ten is **Nothing**, or stage 2 waits | Measuring it with no rule | Q8 |

## Requirements

### FX1. The tip comes before Plan (D5, F1, F6)
Choosing a repository shows its tip at the bottom of the form. The line goes away, and does not come back on that page, once the person presses **Add**, ✕ or **Plan**. It counts as shown once.

With the repository on **Auto**, nobody knows which tip is due until Maku has chosen, so the tip still comes with the plan. **Add** there makes the plan out of date: the form
says "The request changed after this plan. Press Plan again to start it.", and **Start** is disabled. Another check of the same plan keeps the tip.

A kept tip still goes straight into an empty request. If something is already written, it shows as the line instead of being lost.

### FX2. Every tip has words to add (D4, F2, F3)

| Entry | Words |
|---|---|
| `plan-first` | `Plan first.` Maku already reads this as "show me a plan before the code" |
| `split` | `Only this part: ` |
| `smaller` | `Only change: ` |

The catalogue refuses an entry without words. So **Add to my next task** and "It will be in your next request on *repository*." are true for every tip, and `used` always means that the words were added.
The `plan-first` line becomes "Next time, ask for a plan first."

### FX3. One start line, written once (F5)
The broker sends `startLine`: "Last time this " + what went wrong + ". " + the entry's line without "Next time, ". The web, the terminal and MCP print it as it is.

### FX4. ✕ only hides (D6, F10)
Nothing is sent, and the tip stays in the bell. **Dismiss** stays in the room and the bell.

### FX5. A stopped task's tip follows the last task (F7)
Keeping or dismissing it from a room records that room first.

### FX6. The first switch covers both forms (F8)
It turns off the question, and also the tip under a stopped task. The labels become "After a task, ask what went wrong or suggest a tip" and "When I start a task, show a tip".

### FX7. Ask about work that was handed back (D3)

| Maku handed the task back because | It asks |
|---|---|
| A requirement was not met (`not_met`) | Yes |
| The review rounds ran out (`review_rounds_exhausted`) | Yes |
| The checks stayed red (`ci_red`) | Yes. When the cause is the repository's own CI, **Nothing** shows it |
| The branch conflicts (`not_mergeable`) | No: it says nothing about the request |

### FX8. Say why, and accept "Nothing" (D2, D7, F11)
- The broker sends `why`, the first signal that holds: `closed`, `reverted`, `handed_back`, `changes_asked`, `human_commits`, `steered`. The page puts its sentence before the question.
- **Nothing** is stored and counted as `fine`. It shows "Noted." with **Change**, and brings no tip.
- The tip links its source. The bell says "Only you see these."

### FX9. Say when it fails (F9)
The line stays, its buttons work again, and it says "That was not saved. Try again." A failure to *read* tips still shows nothing.

### FX10. Keyboard, touch and phone (F4, F12)
- After a press, the focus goes to a useful place: the line, the bell's message, or the request.
- Every button is at least 40 px high, and 44 on a phone.
- The phone's **More** menu scrolls when it is taller than the screen, and the bell is named "Recommendations" there.
- The bell appears when a tip arrives on the page, without a reload.

### FX11. The gate to stage 2 (D8)
Two conditions exist: a quarter of the questions answered, and a third of the offered tips used. This adds a third: over the same 30 days, at most one answer in ten is `fine`.
Above that, narrow the signals of R1 first. With few users the number is small, so read it with judgement.

```promql
sum(increase(maku_rooms_advice_answers_total{answer="fine"}[30d]))
  / sum(increase(maku_rooms_advice_answers_total{answer!="closed"}[30d]))
```

A tip used from the terminal or MCP is not counted, so the share of used tips is a low estimate.

## Interfaces

| Route | Change |
|---|---|
| `GET /api/rooms/{id}/advice` | `why`, beside `ask` |
| `POST /api/rooms/{id}/advice` | Accepts `fine` |
| `GET /api/advice` | `startLine` and `atStart` on each tip. `atStart` is false when the second switch is off |
| `POST /api/advice/tips` | Accepts `shown` |

**Database:** `'fine'` joins the `answer` check in `20261227214818_advice.sql`, edited in place because #1190 has not merged. If it has merged by then, write a new migration instead.

## Not included
A new icon, a page, ratings on good tasks, joining the skill cards (R14), and marking a tip used from the terminal.

## Done when
1. With a repository chosen: tip, **Add**, **Plan**, **Start**, with one plan.
2. On **Auto**: **Add** disables **Start** and says why.
3. All eight entries can reach `used` from the web.
4. No start line contains "Next time".
5. With the first switch off, an ended room shows nothing, whatever its outcome.
6. At 390 px, every item of the open **More** menu can be reached.
7. `task check` passes, Postgres tests included.
