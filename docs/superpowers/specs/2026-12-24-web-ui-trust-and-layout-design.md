# Web UI 1: trust and layout fixes

**Status:** design. **Programme:** [web UI improvements](2026-12-24-web-ui-improvements-design.md). **Plan:** [plan](../plans/2026-12-24-web-ui-trust-and-layout-plan.md).

**Goal:** nothing on screen is false, cut off or silent. These are corrections: no page changes shape.

## Layout

| # | Requirement |
|---|---|
| T1 | Below 960 px wide, the header puts `.header-actions` on its own row and is not sticky. Below 600 px of height, neither the header nor the dock is sticky. The title column is never under 200 px wide |
| T2 | No table column is unreachable from 320 px up. Error text and repository names wrap; an unreadable row's message spans the row; Rooms stacks below 960 px; a project's `owner/repo#n` wraps; selects have `max-width: 100%` |
| T3 | The "More" menu on Rooms stays inside the window at every width |
| T4 | A focused element is never fully behind the header or the dock: `scroll-padding-block` on the root from `--header-h` and `--dock-h` |
| T5 | The Rooms toolbar's repository select has a fixed width and its hint line reserves its height; the room's band skeleton has its loaded height. Target: layout shift under 0.1 on Rooms and in a room |
| T6 | On a phone, a room's title shows two lines, and Next is never cut |
| T7 | "(asked)" beside a model name reaches 4.5:1 in Day |

## True information

| # | Requirement |
|---|---|
| T8 | Every `Escalated` task gives a need to whoever may retry it. A reason with a need of its own (`split_proposed`, `needs_author`, the failed checks) keeps it; every other one is a `recovery`. The need offers only what the factory accepts for that reason |
| T9 | The budget line has three forms: under 80 % "stops when spent"; 80 to 99 % "close to its limit"; from 100 % "over its limit", with the amount over. It never says a limit will stop a run once it is passed |
| T10 | Merges are counted apart: "After approval" when the reason is `maintainer_approved` or `reentered_approved`, "On its own" otherwise. The decision's outcome reads "Merged after approval" or "Merged on its own" |
| T11 | "Create approval rule" shows only on a pull request's latest decision, when that decision waited for a person under a named policy that is live now. Never for `-` |
| T12 | "Merge and create rule" becomes "Save rule". It sends the request that was previewed; any later edit hides it until the next preview. After it: "Rule saved. #N is not merged yet", with a link |
| T13 | A log that starts after event 1 says "N earlier events not shown" with a **Load them** button |
| T14 | An event with no text to show never draws an empty bubble and never becomes the "Last:" line. `run_timings` and `output_shadowed` get one plain line each |
| T15 | Once a run has ended, a call with no result reads "no result recorded", and its step "Ran N tool calls · M without a result" |
| T16 | The Evidence filter shows which choice is on |

## Acts

| # | Requirement |
|---|---|
| T17 | Every failed read offers a real Retry button (`renderFetchError`). An unreadable repository keeps its link |
| T18 | Every act that sends a request disables its control, says so in the label ("Planning…") with `aria-busy`, and reports its result beside the control. Covers Approve, Deny, Plan, Answer, Start, New room, Fork, Promote to live and the routine editor's Save |
| T19 | "Draft it" becomes "Start a task to write it", with the cost ceiling and one confirmation |
| T20 | Pink marks destructive acts only: `confirmButton` takes a tone. Retry is not pink |
| T21 | An expired session shows "Signed out. Sign in again" and leaves the page as it is. Only a press navigates, and the return address keeps the hash |
| T22 | New task keeps its draft in `sessionStorage` and its open state in the address (`?new=1`), so reload, Back, sign-in and GitHub linking lose nothing |

## Notes

- T8 changes `internal/summary/needs.go`, so the room list, the CLI and the tools gain the need too.
- T9 changes the "stops when spent" sentence in `web/DESIGN.md`.
- The 503 on one repository came from the broker's response cap, fixed by #1148. After the next deploy, check that the page loads.

## Tests

- T8: a table over every escalation reason: none returns no need for a maintainer.
- T9, T10, T13 to T15: fixtures shaped like the live cases (280 % of tokens, 16 approved merges, a log from event 419 of 918).
- T1 to T6: a browser check at 320, 390, 720x450, 768, 1024, 1280 and 1440 px. vitest runs without a layout engine, so CSS rules are also pinned as text, as `overflow.test.ts` does.
