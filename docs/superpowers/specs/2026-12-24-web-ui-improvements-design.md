# Web UI improvements: programme

**Status:** design; decisions U1 to U4 settled with the owner on 2026-12-24. **Scope:** all 156 findings of the web UI review of 24 December 2026, in six pieces, each with its own spec and plan. This document holds what they share. **Baseline:** `9e4527dd`.

## Conclusion first

The review scored the UI 22/40. The content is strong; the arrangement hides it. The reader has to work out what happened and what waits on them, and some numbers are wrong. The programme first makes every page true and usable at any width, then gives shared concepts one form, then rearranges the four busiest areas.

```mermaid
flowchart LR
  t["1 Trust and layout"] --> s["2 Shared parts"]
  s --> m["3 Room page"]
  s --> p["5 Policies"]
  s --> r["6 Routines, Learning, Projects"]
  m --> l["4 Rooms list and phone shell"]
```

## Decisions

| # | Question | Decision |
|---|---|---|
| U1 | What an ended room opens on | The decision card, an Outcome block, then one closed row per run. The whole log is one press away |
| U2 | The stop control on a phone | Stop stays visible in the status band while a run is live. Interrupt appears when the message box is open |
| U3 | Navigation on a phone | A slim top bar and a bottom bar: Rooms with its needs count, Routines, Policies, More. Hidden inside a room |
| U4 | How Policies is organised | The index absorbs Evidence. A repository has three tabs: Policies, Decisions, Edit. Approval memory lists rules, and a new one starts from a decision |

## The six pieces

| Order | Piece | Spec | Plan | Needs |
|---|---|---|---|---|
| 1 | Trust and layout fixes | [spec](2026-12-24-web-ui-trust-and-layout-design.md) | [plan](../plans/2026-12-24-web-ui-trust-and-layout-plan.md) | Nothing |
| 2 | Shared parts | [spec](2026-12-24-web-ui-shared-parts-design.md) | [plan](../plans/2026-12-24-web-ui-shared-parts-plan.md) | 1 |
| 3 | Room page | [spec](2026-12-24-web-ui-room-design.md) | [plan](../plans/2026-12-24-web-ui-room-plan.md) | 2; its composer pull request needs only 1 |
| 4 | Rooms list and phone shell | [spec](2026-12-24-web-ui-rooms-and-phone-design.md) | [plan](../plans/2026-12-24-web-ui-rooms-and-phone-plan.md) | 3 |
| 5 | Policies | [spec](2026-12-24-web-ui-policies-design.md) | [plan](../plans/2026-12-24-web-ui-policies-plan.md) | 2 |
| 6 | Routines, Learning, Projects | [spec](2026-12-24-web-ui-routines-learning-projects-design.md) | [plan](../plans/2026-12-24-web-ui-routines-learning-projects-plan.md) | 2 |

**Against the feature pause** (adoption programme A12, to 31 March 2027): pieces 1 and 2 are fixes. Pieces 3 to 6 rearrange existing pages. None adds a top-level concept, a CRD or a page, and piece 5 removes one.

## Rules for every piece

- `web/DESIGN.md` is the authority. A change that breaks one of its rules edits the rule in the same pull request, with the test that pins it.
- Plain TypeScript and one stylesheet: no framework, no new runtime dependency.
- Text from the broker, GitHub or an agent enters the page as text, never as HTML.
- The browser never decides permission: the broker still checks every act.
- A new field on the wire is optional. An older broker or an old log must still render.
- Every pull request rebuilds `internal/humanapi/ui/dist/` and passes `task check`.
- Only one pull request that touches `web/` merges at a time: each rebuilds the same bundle, and most edit `app.css`. After a rebase, rebuild the bundle; never merge it by hand.

## How we will know

| Measure | Today | Target |
|---|---|---|
| Pages usable at 768 px and at 720x450 (200 % zoom) | Title collapses on every page | All |
| Rooms that wait on a person without saying so | 1 of 4 open rooms | 0 |
| First screen of an ended room states the outcome | No | Yes |
| Height of the resting message box, desktop and phone | 206 and 304 px | About 56 and 60 px |
| Navigation on a phone | 218 to 232 px | 56 px top bar and a bottom bar |
| Repository policy page | 7,583 px | Under 2,500 px per tab, rows closed |
| Layout shift on Rooms | 0.35 to 0.43 | Under 0.1 |
| Heuristic score, same method | 22/40 | 30/40 |

The last target is judgement. Repeat the review after pieces 3 and 6.

## Where each finding goes

`F`, `B` and `C` are the review's design, browser and source findings. The review itself stays out of this public repository, because its screenshots show a private install. Each requirement states what it needs without it.

The room's cloud checks were reviewed after the 156 findings, on 24 December: they are M23 to M29 of the room spec. `C50`, on the same panel, moves there.

`B30` (contrast of disabled buttons) is left out: WCAG exempts disabled controls and `DESIGN.md` sets the value. Many findings overlap, so several share a requirement.

**Design findings**

| Finding | Requirement | Finding | Requirement | Finding | Requirement | Finding | Requirement |
|---|---|---|---|---|---|---|---|
| F1 | T8 | F18 | S12 | F35 | P1, P2 | F52 | L5 |
| F2 | T9 | F19 | S12 | F36 | P1 | F53 | S16 |
| F3 | T10 | F20 | P6 | F37 | P7 | F54 | S16 |
| F4 | M12, M14 | F21 | S5 | F38 | P8 | F55 | R6 |
| F5 | T13 | F22 | L3 | F39 | P6 | F56 | S16 |
| F6 | T20, M7 | F23 | S18 | F40 | P9 | F57 | L8 |
| F7 | L13 | F24 | S18 | F41 | P7 | F58 | L1 |
| F8 | L11 | F25 | R14 | F42 | R7 | F59 | M21 |
| F9 | T3 | F26 | M18 | F43 | R2 | F60 | M4 |
| F10 | T14 | F27 | S1 | F44 | R3 | F61 | S16 |
| F11 | P5 | F28 | S9 | F45 | R9, R10 | F62 | S9 |
| F12 | T11 | F29 | T15 | F46 | R8 | F63 | M18 |
| F13 | P12, P13 | F30 | M12, M13 | F47 | R11 | F64 | M19 |
| F14 | T16 | F31 | L2, M19 | F48 | S20 | F65 | S5 |
| F15 | T17 | F32 | M11 | F49 | L2 | F66 | R13 |
| F16 | L4 | F33 | M12, M15 | F50 | T2 |  |  |
| F17 | M8 | F34 | L6 | F51 | M21 |  |  |

**Browser findings**

| Finding | Requirement | Finding | Requirement | Finding | Requirement | Finding | Requirement |
|---|---|---|---|---|---|---|---|
| B1 | T1 | B9 | T6 | B17 | S14 | B25 | S2 |
| B2 | T4 | B10 | M10 | B18 | S14 | B26 | S16 |
| B3 | T15 | B11 | M17 | B19 | T7 | B27 | L7 |
| B4 | T2 | B12 | S8 | B20 | T6 | B28 | M20 |
| B5 | T2 | B13 | M17 | B21 | T2 | B29 | S9 |
| B6 | T17 | B14 | T22 | B22 | T2 | B30 | left out |
| B7 | T5 | B15 | S12 | B23 | T2 | B31 | S16 |
| B8 | M1, L13 | B16 | P9 | B24 | R5 |  |  |

**Source findings**

| Finding | Requirement | Finding | Requirement | Finding | Requirement | Finding | Requirement |
|---|---|---|---|---|---|---|---|
| C1 | T21 | C16 | S6 | C31 | S17 | C46 | S1 |
| C2 | T12 | C17 | S13 | C32 | S11 | C47 | S3 |
| C3 | T12 | C18 | M29 | C33 | P5 | C48 | M18 |
| C4 | T19 | C19 | P10 | C34 | M17 | C49 | S5 |
| C5 | T18 | C20 | R3 | C35 | S8 | C50 | M26, M27 |
| C6 | T18 | C21 | S13 | C36 | S9, L7 | C51 | S5 |
| C7 | T18 | C22 | R15 | C37 | S15 | C52 | S16 |
| C8 | T22 | C23 | S13, R12 | C38 | S15 | C53 | S7 |
| C9 | L9 | C24 | S13 | C39 | S15 | C54 | M1, M2, M3 |
| C10 | L10, T18 | C25 | S11 | C40 | P15 | C55 | S19 |
| C11 | T18 | C26 | T17 | C41 | R4 | C56 | S19 |
| C12 | S6, R12 | C27 | P3 | C42 | M22 | C57 | S19 |
| C13 | S6 | C28 | S11 | C43 | S15, R12 | C58 | S19 |
| C14 | P10, S6 | C29 | P13 | C44 | S9 | C59 | S19 |
| C15 | T18 | C30 | S17 | C45 | M20 |  |  |

## Out of scope

- A new theme, typeface or brand.
- Server work beyond the optional fields `mergedBy`, `prURL` and `lastCheck`, the wider recovery need (T8), and the account pages.
- Pages for things the install does not have.
