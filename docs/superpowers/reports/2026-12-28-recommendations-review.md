# Recommendations: review of stage 1

**Date:** 2026-12-28. **Read at:** #1190 `0b13c2d8` (broker) and #1191 `1d668f1a` (web), both open. That evening both were
rebased onto main (`e071b0ec`, `39bb67ef`); the recommendation code did not change, and the fixes were tested again there. **Leads to:**
[stage 1 fixes](../specs/2026-12-28-recommendations-fixes-design.md) and [routine suggestions](../specs/2026-12-28-routine-suggestions-design.md).

## Conclusion

The design is sound and matches common practice: one tip at a time, at a moment of rest, private, easy to turn off, no model. **Do not merge #1191 as it is.**
On the start form, **Add** leaves a **Start** button that does nothing and says nothing. Two other faults make the 30-day numbers that decide stage 2 wrong.

| Severity | Count | What |
|---|---|---|
| Blocks the merge | 3 | F1 to F3 |
| Fix in the same pull requests | 9 | F4 to F12 |
| Known, left as it is | 5 | L1 to L5 |

## How it was checked

| Check | Done |
|---|---|
| Code of #1189, #1190, #1191, `internal/skillrec` and the routines | Read |
| Pages, at 1280 and 390 px, light theme | Rendered with a fake API, measured in Chromium |
| Dark theme | Only the start form and the bell, with the fixes |
| A screen reader, a real cluster | **Not checked** |
| Each fix | Tried in a throwaway copy: its tests fail before and pass after |
| Store tests with Postgres | **Not run**: no Docker on the machine |

## Findings

"Seen" is how it was confirmed: B in a browser, T by a test, C by reading the code.

| # | Finding | Seen | Where |
|---|---|---|---|
| **F1** | **Add, then Start, sends nothing and shows no message.** Add changes the request without telling the form that its plan is out of date | B | `newtask.ts` `complete` |
| **F2** | **Three of the eight tips can never count as used** (`plan-first`, `split`, `smaller`): the start line has no button for them. The stage 2 gate is "a third of offered tips used" | C | `newtask.ts` `tipLine` |
| **F3** | **Keeping one of those three promises something false:** "It will be in your next request". Nothing is added to it | C | `advice.ts` `offer` |
| F4 | On a phone, the open bell pushes the top of the **More** menu off the screen, out of reach. The bell has no name there | B | `app.css` `.bottom-more` |
| F5 | The start line reads "Last time this went off course. **Next time**, say…". The design says "Say what to leave alone" | B | `advice.go`, `client.go`, `newtask.ts` |
| F6 | The tip vanishes when **Plan first** or **Workflow** changes: each check counts it as shown, and the second gets none | T | `advice.go` `startTip` |
| F7 | On a repository's second stopped task, a kept tip is offered again after a reload | T | `advice.go` `adviceAct` |
| F8 | With both switches off, a stopped task still shows its tip | T | `advice.go` `adviceOf` |
| F9 | A failed press hides the line, or does nothing in the bell. No message | B, C | `advice.ts`, `bell.ts` |
| F10 | ✕ at the start dismisses the tip for up to 90 days, though it looks like "close" | C | `newtask.ts` |
| F11 | Nothing says why the question is asked, where the tip comes from, or that only this person sees it. No answer says "nothing was wrong", so false alarms cannot be counted | C | `advice.ts`, `signal.go` |
| F12 | After each press the keyboard focus is lost. Buttons are 32 px high, the bell 28; the design system asks for 40, and 44 on a phone | B | `advice.ts`, `app.css` |

Also in the fixes: a task handed back as `not_met`, `ci_red` or `review_rounds_exhausted` asks nothing today, though a person has to finish it (T). An answer
whose tips are all dismissed makes the line vanish without a word (C). The bell appears only after a reload (C). CodeQL alert 488 on #1190 is addressed by
keeping the request's `act` out of the error text; only CodeQL's next run can confirm it.

### Known, left as it is

| # | What | Why |
|---|---|---|
| L1 | "Update branch" counts as a person's commit | Accepted in R1. The new answer **Nothing** measures how often it misfires |
| L2 | A bell usually means notifications | Decided in Q23 |
| L3 | Skills have their own "Recommended" cards, with other words | R14 joins them in stage 2 |
| L4 | Two bells are mounted per page, each reading `/api/advice` | One small request; not worth shared state |
| L5 | A tip shown in the terminal or over MCP cannot be marked used | The gate's number is a low estimate. Say so when reading it |

## Against common practice

| Practice | Source | Stage 1 | After the fixes |
|---|---|---|---|
| Speak at a boundary of the work | [Field study, 15 developers](https://arxiv.org/html/2601.10253v1): 52% engaged after a commit; 62% dismissed mid-task | Yes | Yes |
| Under 10% effective false positives | [Google Tricorder](https://abseil.io/resources/swe-book/html/ch20.html) | Not measurable | **Nothing** is counted |
| Say why | [Microsoft, guideline 11](https://www.microsoft.com/en-us/research/blog/guidelines-for-human-ai-interaction-design/) | No | The signal and the source |
| Easy to dismiss, and to correct | Same, guidelines 8 and 9 | Mostly | ✕ only hides; Dismiss dismisses |
| Say what an action will do | Same, guideline 16 | Wrong for three tips | Yes: all eight tips add words |
| Global controls | Same, guideline 17 | One gap (F8) | Yes |
| Clear states, completed on its own | [Azure Advisor](https://learn.microsoft.com/en-us/azure/advisor/advisor-azure-state-management) | Open, used, dismissed | Same. A routine suggestion ends once it is set up |
| Say where the data comes from | [Nielsen Norman Group](https://www.nngroup.com/articles/recommendation-guidelines) | No | Yes |

The field study is small, and its numbers come from another product. They support the choice of moment, not a target.

## Should Maku suggest upkeep routines?

**Yes, on evidence only:** when a routine's own free check would find work today. "3 Renovate pull requests have failed for more than a day" is a reason;
"teams like yours use this" is not. It belongs on the Routines page, for people who can turn it on, one at a time.

The owner agreed on 28 December, and decided the next day to ship it in v0.67.0.
