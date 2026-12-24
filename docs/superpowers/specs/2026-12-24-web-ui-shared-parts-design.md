# Web UI 2: shared parts

**Status:** design. **Programme:** [web UI improvements](2026-12-24-web-ui-improvements-design.md). **Plan:** [plan](../plans/2026-12-24-web-ui-shared-parts-plan.md).

**Goal:** one way to show a date, an amount, a person, a state, an error or a confirmation. Today most have 5 to 11 variants. The four redesigns that follow use these parts.

## One helper each

| # | Concept | The one form |
|---|---|---|
| S1 | Date | Relative with the exact time on hover (`timeText`); one absolute form, "25 Dec, 08:15", in the reader's zone, with the year when it differs. A schedule written in UTC also shows local time. Messages get a day separator |
| S2 | Money | One `usd(microUSD)`: thousands separators, two decimals, "under $0.01" for a smaller non-zero amount |
| S3 | Person | `personName`: "you", else `@login`, else a short id. Never `human:…` |
| S4 | State and mode | One `statePill` and one `modeBadge`, words in sentence case |
| S5 | Code | Every reason code goes through `REASONS`. An unknown one reads "Something this page does not know (`code`)". A test fails when the broker can send a code with no words. Provider errors get a sentence, with the raw text folded |
| S6 | Confirmation | An inline box: what will happen, what it may cost, Confirm and Cancel. It does not time out. Used by Codify, Stop a lesson, coordination acts, policy exceptions and "Use this template" over edits |
| S7 | Copy | One `copyButton`: "Copied" only after the clipboard took it, for 2 s |
| S8 | Address | One `syncQuery` helper. Every filter survives reload, Back and a shared link |
| S9 | Page frame | `mountShell` everywhere but the room: breadcrumb in the header, tab title "Page · Maku". A room's tab says its status in words, with "(1)" when it needs you |
| S10 | External link | "↗", a new tab, and "(opens in a new tab)" for assistive technology |

## States

| # | Requirement |
|---|---|
| S11 | Loading, empty and failed always keep the page's shell. Loading uses `loadingSkeleton`; failed uses `renderFetchError`; empty says what the thing is and how to get one |
| S12 | An unknown room asks for the summary first. On 404 it shows one message inside the shell, and draws no room |
| S13 | A refresh keeps the reader's place: unchanged blocks are not rebuilt; folds, focus and typed text survive |

## Accessibility and polish

| # | Requirement |
|---|---|
| S14 | Targets are 40 px, and 44 px on a phone: table links, `summary`, form buttons and step lines included |
| S15 | Refresh times are not announced; a warning is announced once, when it changes. Nothing looks pressable that does nothing. A greyed control says why in visible text. Names match visible labels |
| S16 | Text that is cut has its full form on hover and for assistive technology; counts agree in number ("1 needs you"). Buttons use sentence case. Every field has a visible label, 8 px from its control. The browser's own fieldset border is gone. Radii and colours come from tokens |
| S17 | The theme is applied before first paint by a small same-origin script. The install warnings are one folded line with `role="status"` |
| S18 | One word per thing: "policy", not "class"; "rule", not "grant"; "Pause updates" for a page's refresh, "Pause" for a routine. Each page has one sentence under its title and a docs link |

## Account pages

| # | Requirement |
|---|---|
| S19 | `/link/github` and `/link/slack`: every refusal is a full page with a button for the next step. A successful post redirects (303), so reload is safe. They use the app's chosen theme, from a cookie that holds only `light`, `dark` or `system`, and its date form |
| S20 | System says who you are signed in as, and whether GitHub is linked |

## Limits

- No framework and no new dependency.
- The wire keeps `class` and `grant`: only words on screen change.
- S14's step lines grow on phones only, so desktop density stays.

## Tests

Each helper has a table test. A source test refuses new copies: `Intl.NumberFormat`, `toLocaleString` and `clipboard.writeText` appear only in their helper's file.
