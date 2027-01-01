---
name: maku
description: The room UI of maku, the log of record for agent runs, in the Ogenki design system's Night and Day.
colors:
  night-page: "#0d1330"
  night-card: "#161c42"
  night-raised: "#1f2754"
  night-line: "#3a4478"
  night-ink: "#eef0fa"
  night-ink-muted: "#a9b1d6"
  night-blue: "#5aa9f0"
  night-violet: "#a78bfa"
  night-green: "#3ddc97"
  night-amber: "#ffb547"
  night-pink: "#ff6fb5"
  night-input: "#6f79b0"
  night-warning-text: "#ffcf85"
  night-ink-on-accent: "#0d1330"
  day-page: "#f5f6fc"
  day-card: "#fdfdff"
  day-raised: "#eceef8"
  day-line: "#b9bfdc"
  day-ink: "#12163a"
  day-ink-muted: "#545b85"
  day-blue: "#1d63b0"
  day-violet: "#6a4bd8"
  day-green: "#11795a"
  day-amber: "#965800"
  day-pink: "#c2306f"
  day-input: "#7a82a8"
  day-warning-text: "#6b3f00"
  day-ink-on-accent: "#fdfdff"
typography:
  display:
    fontFamily: "Space Grotesk, Arial, sans-serif"
    fontSize: "32px"
    fontWeight: 700
    lineHeight: "40px"
  heading:
    fontFamily: "Space Grotesk, Arial, sans-serif"
    fontSize: "22px"
    fontWeight: 700
    lineHeight: "30px"
  body:
    fontFamily: "Inter, Arial, sans-serif"
    fontSize: "16px"
    fontWeight: 400
    lineHeight: "26px"
  small:
    fontFamily: "Inter, Arial, sans-serif"
    fontSize: "14px"
    fontWeight: 400
    lineHeight: "20px"
  mono:
    fontFamily: "JetBrains Mono, Courier New, monospace"
    fontSize: "14px"
    fontWeight: 400
    lineHeight: "20px"
    fontFeature: "tnum"
  eyebrow:
    fontFamily: "JetBrains Mono, Courier New, monospace"
    fontSize: "13px"
    fontWeight: 500
    lineHeight: "16px"
    letterSpacing: "0.08em"
rounded:
  control: "6px"
  row: "8px"
  card-legacy: "12px"
  md: "16px"
  pill: "9999px"
spacing:
  "1": "4px"
  "2": "8px"
  "3": "12px"
  "4": "16px"
  "6": "24px"
  "8": "32px"
  "12": "48px"
  "16": "64px"
components:
  card:
    backgroundColor: "{colors.night-card}"
    textColor: "{colors.night-ink}"
    rounded: "{rounded.md}"
    padding: "16px"
  card-hover:
    backgroundColor: "{colors.night-raised}"
  button:
    backgroundColor: "{colors.night-card}"
    textColor: "{colors.night-ink}"
    rounded: "{rounded.control}"
    padding: "2px 10px"
  button-primary:
    backgroundColor: "{colors.night-blue}"
    textColor: "{colors.night-ink-on-accent}"
    rounded: "{rounded.control}"
  input:
    backgroundColor: "{colors.night-card}"
    textColor: "{colors.night-ink}"
    rounded: "{rounded.control}"
    padding: "2px 6px"
  chip:
    textColor: "{colors.night-ink-muted}"
    rounded: "{rounded.pill}"
    padding: "0 8px"
    typography: "{typography.small}"
  needs-pill:
    backgroundColor: "{colors.night-amber}"
    textColor: "{colors.night-ink-on-accent}"
    rounded: "{rounded.pill}"
    padding: "2px 10px"
---

# Design System: maku

The one reference for UI work on `web/`. The values live in `web/src/app.css`; this file says
how to use them. When the two disagree, `app.css` and its tests win and this file is stale: fix it
in the same change. The frontmatter lists the Night value of each component; Day swaps every
`night-*` for its `day-*` twin.

## Overview

**Creative North Star: "A healthy system at night"**

maku borrows Ogenki's Night Ops look: the precision of an operations console, calm and dark,
with light only where it means something. A room page is read for long stretches by someone
deciding whether an agent may act, so the surfaces stay quiet and the colour is spent on state:
what is running, what waits on you, what failed.

The density is that of a working tool, not a landing page. A tool call is one line, a status is a
word with a colour, a number carries its unit. Space Grotesk names things, Inter carries the
prose, JetBrains Mono carries everything a machine wrote: ids, commands, timestamps, counters.

**Key Characteristics:**
- Two themes on the same token names: Night (`.dark`) and Day (`:root`, the default).
- Flat, bordered surfaces in three steps: page, card, raised.
- One type scale of five sizes; emphasis by weight or colour.
- Colour means state; a state is always a word too.
- One gradient per screen: the aurora, on the budget bar only.

## Colors

A deep navy ground with a cool blue voice; amber, pink and green are kept for state.

### Primary
- **Signal Blue** (night `#5aa9f0`, day `#1d63b0`): links, the primary button, the focus ring
  (`--link`, `--primary`, `--ring`), a running state, the selected card's border, the writer's
  lane on the rail (`--flow-writer`).

### Secondary
- **Judge Violet** (night `#a78bfa`, day `#6a4bd8`): the judge's lane on the rail
  (`--flow-judge`). Nowhere else.

### Tertiary (state)
- **Healthy Green** (`--success`, `--success-text`): finished, done, a live class.
- **Waiting Amber** (`--warning`, `--warning-border`, `--flow-plan`): something waits, the
  Needs you pill, a plan step no run has reached, a budget past 80 %. Amber text on a tint uses
  `--warning-foreground` (night `#ffcf85`, day `#6b3f00`), never the base amber.
- **Critical Pink** (`--destructive`, `--destructive-text`): failed, denied, an error, a budget
  spent.
- **On the Now band** (`--band-destructive-text`, `--band-success-text`): the band's 14 % tint costs
  Day's pink and green their 4.5:1, so Stop, a spent budget and a live merge badge on it take
  derived twins (Day `#b02a64`, `#0f6e52`; Night keeps its bases). The Derived-Token Rule below.

### Neutral
- **Night Ground / Day Paper** (`--background`, `--muted`): the page, and inset surfaces.
- **Panel** (`--card`): cards, the table, bubbles, inputs.
- **Raised** (`--surface-raised`): the dock, a hovered card, table headers.
- **Hairline** (`--border`): every 1 px border and divider. Decorative: about 1.8:1 on a card,
  never the only edge of something you must find. The boundaries that must be seen meet 3:1:
  `--input`, a state border (`--warning-border`, `--destructive`), the focus ring, a status icon.
- **Ink / Muted Ink** (`--foreground`, `--muted-foreground`): text and secondary text, readable on
  all three surfaces in both themes. `--placeholder` is muted ink.
- **Input Edge** (`--input`, night `#6f79b0`, day `#7a82a8`): a form control's boundary, derived to
  reach 3:1 on a card and on the dock where the hairline does not.
- **The maku mark** keeps its own colours (`#8B5CF6` core with `#0A0A0F` ink in Day,
  `#F3F2FA` in Night); Ogenki's logo blue is not used.

### Named Rules
**The Word-and-Colour Rule.** A state is always a word plus a colour: "Waiting for you" with an
amber clock, "rejected" with its icon. Never a coloured dot, border or bar alone.

**The Ink-on-Accent Rule.** Text on an accent fill (the primary button, the Needs you pill, a
solid warning) uses `--ink-on-accent`, or a semantic twin set to the same value (`--primary-foreground`,
`--warning-solid-foreground`, …), never literal white. The twins repeat the hex rather than
`var()` it; `contrast.test.ts` pins them equal.

**The Derived-Token Rule.** When an Ogenki value misses its contrast pair, keep the Ogenki value
and give that one use a derived token (`--input`, `--warning-foreground`). Never shift the base.

## Typography

**Display Font:** Space Grotesk (with Arial, sans-serif)
**Body Font:** Inter (with Arial, sans-serif)
**Label/Mono Font:** JetBrains Mono (with Courier New, monospace)

**Character:** a geometric grotesk for names and titles over a neutral workhorse sans; the mono
is not a costume, it marks text a machine produced.

All three are variable WOFF2 files self-hosted in `web/src/assets/fonts/` under the SIL Open Font
License 1.1 (`LICENSE-space-grotesk.txt`, `LICENSE-inter.txt`, `LICENSE-jetbrains-mono.txt`),
loaded with `font-display: swap` from the page's own origin. No font CDN; the CSP stays
`font-src 'self'`. Every family goes through `--font-display`, `--font-sans` or `--font-mono`.

### Hierarchy
- **Display** (700, 32 px / 40 px, `--text-display`): kept in the scale, used by no surface since
  the room's title moved to Heading (2026-12-18): at 32 px it out-shouted the Now band, the line the
  page exists to show.
- **Heading** (700, 22 px / 30 px, `--text-heading`): the room's title (one line cut with an
  ellipsis, the whole of it in `title=` and the page's `<title>`; two lines on a phone), the
  wordmark, a list or settings page title, a settings section.
- **Body** (400, 16 px / 26 px, `--text-body`): prose, bubbles, h2 to h4 (in 700). The log's
  measure is `--log-w` (72ch).
- **Small** (14 px / 20 px, `--text-small`): meta, chips, code, tool I/O. Code, ids, times and
  counters set it in mono with tabular numerals.
- **Eyebrow** (mono 500, 13 px / 16 px, uppercase, `letter-spacing: 0.08em`, `--text-eyebrow`): a
  label that names a column, a fact or a group (`TOKENS`, `NEXT`, `STATUS`). One shared rule in
  `app.css`; a component sets only its colour.

### Named Rules
**The Five-Sizes Rule.** 32 / 22 / 16 / 14 / 13 and nothing else. Emphasis is weight (700) or
colour, never a sixth size. `web/test/type-scale.test.ts` refuses a `font-size` or a `font:`
shorthand off the scale.

**The Label-Not-Kicker Rule.** An eyebrow names what follows it on the same line or in the same
column. It is never a kicker above a heading and never a sentence.

## Layout

The room page is three bands: the header (title strip), the log with the rail beside it from
1100 px, and the dock pinned at the foot. From 1100 px the transcript keeps a reading measure
(`--measure`, 104ch) with the 360 px rail right beside it: the window's leftover width is the
page's right margin, never 2000 px cards or a rail at the far edge. The transcript and the dock's
composer start at the header strip's left edge (`--strip-x`, measured by `room.ts`), so the title,
the Now band and the conversation share one left edge, and the title and the band end where the
rail does (the nav alone stays at the window's right); the composer takes the transcript's text
width, the session line and the connection the rail's column. **At rest the dock is one 40 px line**
(`data-rest`, `dock.ts`): the field and the connection. It opens on focus, `/`, a draft or a note put
in the field, stays open while it holds text, a send in progress, an error or a receipt, and folds on
Escape or on a press elsewhere once that press has landed. It is the same field in both, and a page
that follows its tail returns to its end when the dock's height changes. On a phone the resting dock
drops the session line: Stop stays on screen in the band's pinned row (Now band), and Interrupt comes back with the open composer. Below 1100 px the rail folds into a
labelled strip (each run's persona and its state glyph, or "Run setup" when no path is drawn) that
opens it as a drawer, Run setup and Links with it. The header is pinned from 960 px up, the
title keeping at least 200 px beside the navigation. Under 960 px the navigation takes a row of its
own and the header scrolls away; on a phone the bottom bar is what stays; under 600 px of height (200 % zoom on a laptop) the dock is not
pinned either. `pinned.ts` publishes what is pinned as `--header-h` and `--dock-h`, zero for a part
that scrolls away, and the root's `scroll-padding-block` reads both, so nothing the keyboard or a
link reaches lands under them. A page that is still
loading holds the places it knows (the navigation, the repository select, the
header of a room), and a room appears once, when its first state, summary and needs are in: layout
shift stays under 0.1. No table column is ever
unreachable: a room is the same two lines at every width, Routines stacks each row into a short block under 900 px, Projects under
600 px, and a long repository name wraps. Phone breakpoints sit at 640 px (header and dock reflow, the settings nav becomes a
scrolling row) and 720 px (settings forms, repository, decision and backtest tables stack into
labelled rows without horizontal page scrolling). Policy modes use a native radio group labelled
Off, Shadow and Live; Off serializes as `disabled`.

Spacing tokens are the Ogenki 4 px scale (`--space-1` to `--space-16`: 4, 8, 12, 16, 24, 32, 48,
64), for new work: most existing rules still write literal px (6, 10, 14 among them), and only
`--space-4` (card padding) is referenced so far. The same holds for the raw Ogenki tokens
(`--surface-*`, `--line`, `--blue`, …): declared and pinned, while rules read the semantic
names. Page
gutters are 16 px at every width; the settings pages inset their content 16 px more. Group tightly, separate generously.

Every interactive target reaches `--hit`: 40 px on a dense desktop, 44 px at 640 px and below. A
control drawn smaller extends with a pseudo-element, never over a neighbour's. That holds for a fold's
`summary`, a form's controls and a link alone in a cell or a row. Two exceptions: a link inside a
sentence, and the lines of a room's log above 640 px, which stay dense.

## Elevation & Depth

Flat by tone. Depth comes from the three surfaces (page, card, raised) and the 1 px hairline, not
from shadows. Cards carry none. The shadows that remain:

### Shadow Vocabulary
- **Dock** (`--shadow-dock`): under the dock that floats over the stream, and the rail drawer.
- **Ring** (`--shadow-border`): the log's own boxes, which are not cards: a bubble and the brief
  (both at `--radius-card`, 12 px), the checked delivery segment, and the rail popover (with the
  dock shadow).
- **Hover ring** (`--shadow-border-hover`): a button, a need's Go link and a rail button on
  hover.

### Named Rules
**The No-Glow Rule.** No glow backgrounds, no coloured halo, no glass on a working page. The two
rings that move (the running dot's sonar, the live rail node's breathing ring) are motion gated on
liveness, drawn as a stroke whose opacity (and, for the sonar, scale) changes, never a box-shadow;
once the room is quiet they are gone.

**The One-Gradient Rule.** At most one gradient per screen. `--aurora-bar` (pink to violet,
90deg) fills the room page's token budget bar (`.meter-bar::after`) and nothing else. Night uses
Ogenki's aurora; Day derives its own from Day pink to Day violet, so both stops hold 3:1 on the
bar's track (the bar is a meaningful graphic). A budget
past 80 % or spent turns its bar solid amber or pink. The evidence bar repeats once per policy on
the Policies index and a repository page, so it fills with solid `--primary`, muted when blocked.
`web/test/surfaces.test.ts` pins the one user. The one exception is motion, not a fill: the Now
sentence's sheen, a transparent band of the panel's own colour that slides across that one line by
`transform` while the room is alive (Motion, below). It paints nothing at rest.

## Shapes

Gentle, concentric corners. A card is 16 px (`--radius-md`), a row (a call's body, the
composer, the YAML editor) 8 px (`--radius-row`), a control 6 px (`--radius-control`), a pill
9999 px. A box inside a bordered box takes the outer radius minus the border (a tool row's
summary is `calc(var(--radius-md) - 1px)`). `--radius-card` (12 px) survives on bubbles and
the brief, their tail corner `--radius-control`; new work uses `--radius-md`. Inline code and a copy
button take `--radius-control`. The radii off the scale that stay are a
focus ring's (2 px), a sub-control track's (the budget meter's 3 px, the approval bar's end,
the section nav's 2 px underline) and a sparkline day's 3 px: each draws a mark smaller than a
control. Every other corner is a token; `polish.test.ts` refuses a literal.

Borders are 1 px, with the side stripes listed under Don't as the only exceptions.

## Components

### Buttons
- **Shape:** gently rounded (6 px), 1 px hairline, card fill.
- **Primary:** Signal Blue fill with ink-on-accent text (approve, Open the pull request, and Send
  while a run is on: with none on, Send is secondary, since a note for a later run is not the page's act).
  Send keeps the open composer field's height (two lines) and sits at its bottom edge: a field
  that grows with its text never stretches it. Steer now, the secondary button beside it, matches.
- **One question, one blue answer.** A card in Needs you is headed by the question it asks (a dropped
  dependency's by what happened, "#12 was dropped"); one answer is Primary, the others secondary. Under each answer that starts a run: what starts and its
  ceiling, or "Cost not known." when the broker holds none.
- **Destructive** (`tone: "destructive"` on `confirmButton`): only an act that ends or discards
  something (Interrupt, Stop, Close room), in pink. An act that asks first for another reason is
  plain. One that only spends (Retry) or refuses (Deny) is never pink; Retry, the one act its card is
  for, is primary.
- **Ghost (deny):** the destructive word, no border until hovered, then a 10 % pink tint: `Stop now`
  on a skill.
- **Secondary** (`button.secondary`): an act beside a fact, small muted text, no fill and no
  border until the hover ring. The rail's `Stop offering <skill>` wears it: it stops offering a
  skill, so it must never look like the band's destructive Stop, which stops the task.
- **Hover / Focus / Active:** hover adds the hover ring (150 ms ease-out); focus is the ring
  below; press scales to .96 only where motion is welcome; disabled is 55 % opacity. A button
  busy with its own request (Send or Steer now awaiting its ack) keeps full strength and says so in its label
  (`Sending…`, `aria-busy`); a disabled segment keeps its muted text at 4.5:1 and dashes its edge
  instead of fading.

### Chips
- **Style:** a pill with a hairline border and muted small text (`.chip`). A state is `statePill` and a
  mode is `modeBadge` (`web/src/badges.ts`): sentence case, the border and text in the tone of the state.
- **Needs you pill:** solid amber with ink-on-accent text, the count in bold.

### Cards / Containers
- **Corner Style:** 16 px (`--radius-md`).
- **Background:** Panel (`--card`).
- **Shadow Strategy:** none (see Elevation & Depth).
- **Border:** 1 px hairline. A refused call tones its border `--warning-border`, a failed call
  `--destructive`. On a project's page an issue that needs you wears `--warning-border` and a running
  one `--primary`, each beside the words that say so. A pending approval or need keeps a 3 px `--warning-border` bar on its left
  edge (the owner's choice, #345), drawn straight between the 16 px corners, never bent round
  them. An expired approval (`data-state="expired"`) greys that bar to `--border` and sets
  `Expired` in bold `--warning-foreground`: a word plus a tone, never the tone alone.
- **Hover:** a link card (settings home) fades a raised layer in behind its text and lifts 1 px.
- **Selected:** the 1 px border turns `--primary`. Today only the policy or the workflow a link points at
  (`.class-card:target`, or `data-linked` once the page drew it) and a workflow's open stage are selectable.
- **Internal Padding:** 16 px (`--space-4`). A tool row keeps its dense 6 px / 10 px summary.

### A row with acts
A Routines row (`routine-table.ts`) keeps its acts in one **Actions** fold, all the same size, and is a
`<tbody>` of two lines: the facts, then the line where its question (`confirmBox`) and the answer open.
Acting reads and redraws that row alone, and the keyboard goes back to its **Actions**. A reader who may
not act gets no button to press: one line above the table says who may.

### Workflow row
A workflow is a card on the Workflows page (`web/src/workflows-page.ts`), one under the other. Its stages are
boxes on the page's surface (`.stage-box`, 6 px corners), each in the column its stage has in every card, and
one hairline runs behind them. Dashed is a stage that runs only where a repository asks for it, and its text
says so. **yours**, in mono and the link's colour, marks what the platform's config sets; a workflow that is
all the platform's wears it once, beside its name. The arrow between two cards is where a failed task goes.
How the workflow has done is a line of text under its stages, two once its settings have changed
(`web/src/workflow-results.ts`): in the card's own ink, the merged count first and bold, with no colour, no bar
and no arrow up or down. It states facts and never ranks.
At 900 px and below the boxes stack in one column. A box is a button: it opens its stage at the foot of the
card, on the page's surface (`.stage-panel`), one in each card, and a 10 % blue tint marks it.

The open stage (`web/src/stage-panel.ts`) is where a person tries a change. Every setting that a workflow may set has
a select, all of one width, with where its value comes from, or what it was, beside it. What the changes do stands at
their right from 1100 px on, and under them below that: one sentence with its first words bold, the code to copy, which
scrolls in its own box, and one primary button. It answers in place: the page never moves, and after 300 ms of waiting
the old answer dims. A refused setting says why under it, in `--destructive-text`. Opening a stage moves no focus,
Escape closes it and goes back to its box, and in one column it is a band under that box.

### Inputs / Fields
- **Label:** always visible, 8 px from its control (`labelled`, `label.field`). A placeholder is an
  example, never the label. A group of fields is a hairline box, never the browser's groove.
- **Width:** a short value gets a short box (a number 7em, a cron its 16 characters); only prose runs
  the full width. A form shows what most people set, and folds the rest under **Advanced**, open at first
  only when a value in it differs from what it would inherit. An inherited value stays an empty box whose
  hint names it.
- **A length of time** is shown and taken as `1 d 6 h` (`go-duration.ts`), whatever the wire's form.
- **Buttons and folds** use sentence case: "Close room", "Show all".
- **Style:** card fill, 1 px `--input` edge (3:1), 6 px radius, placeholder in muted ink.
- **Focus:** the ring below.
- **A draft is never lost:** the New task form keeps its text, repository, project and plan in
  `sessionStorage`, and the address says it is open (`?new=1`). Starting the task drops the draft.
  A plan in a project opens on its own page, and the form keeps the link.
  A plan takes the focus when it arrives; once the request changes, it says it is out of date and Start waits.
- **An act on its way:** `busy` (`busy.ts`): the pressed button is disabled and `aria-busy`, and its
  label says what it does ("Planning…", "Approving…"). The answer, good or bad, is one line with
  `role="status"` beside that button, never only at the top of the page.
- **A project's age (`/projects/{id}`):** "Last synced 2 min ago" is a line of its own, outside any
  live region: a refresh that brings nothing new changes that line alone. Only a project the
  factory stopped refreshing is news, `role="status"`, in words that hold no age.
- **The session ended:** one line over the page, "Signed out." beside **Sign in again** (`signIn`,
  `api.ts`). The page never leaves on its own: only that press navigates, and it comes back to the
  same address, hash included.
- **A read that failed:** `renderFetchError` (`controls.ts`): why, in the place of what could not be
  read, beside a **Retry** button that reads it again. The text never tells the reader to retry
  without that button, and a row that names something keeps its link.
- **Error:** the field's message in `--destructive-text`; the YAML gutter marks the line in bold
  pink.

### Navigation
- **Primary nav:** one horizontal link group (`.primary-nav`) inside `.page-header .header-actions`
  across every route (`Rooms`, `Projects`, `Routines`, `Repositories`), each with its
  1.5 px-stroke icon and full header foreground ink, driven by a single `GET /api/install`
  capability probe (`Rooms` always shown; `Projects` and `Routines` shown when their
  capability is enabled, `Repositories` when policies, approval memory or skills are (linking to
  `/policies/approval-memory` when only approval memory is)); the
  active section takes a `--primary` border and subtle tint with `aria-current="page"`. Beside the
  theme toggle sits a compact icon-only **System** gear link (`.system-link`, `aria-label="System"`,
  always visible) pointing to `/system`. At 640 px and below, the
  header is a 56 px bar with the mark, the title and the page's one act, and the links move to the bottom
  bar. A page without that bar keeps `.header-actions` on row 2.
- **Bottom bar** (`bottombar.ts`, 640 px and below): Rooms with how many things need you, Routines,
  Repositories and More (Projects, System, the theme), pinned at the foot, 56 px plus the safe area.
  A section the install does not enable is not shown. The count is read once per page; without an answer
  there is none. `ShellOptions.bottomBar: false` turns it off. `#app` ends above it.
- **A room on a phone** has no bottom bar: the composer keeps the foot. Its top bar holds the mark and
  `‹ Rooms` with the same count (`.room-back`); the other links are one press away, on the list.
- **Filled-in form:** a form opened from a decision (Approval memory) shows what the decision said in
  read-only fields on the page's surface. Only what could not be read can be typed, and a notice says so.
- **Policy row:** a policy on its repository's page is one row (`.class-card-head`, the summary of a fold):
  name, mode, what it merges on two lines at most, progress, next step. The whole row opens it; no link or
  button sits in it.
- **Page tabs:** a page below a section may have tabs of its own (`.page-tabs`: one repository's
  `Policies`, `Decisions`, `Edit`, `Skills`, `Suggestions`), inside `main`, each a real address (`?tab=`), switched in place with
  `aria-current="page"` and the same 2 px blue bar.
- **Section nav:** unified sub-section tabs (`.section-nav`) on tabbed sections (`Repositories`:
  `Repositories`, `Approval memory`; `Routines`: `Active`, `Catalog`), small 500 text in
  muted ink; the current page in full ink with a 2 px blue bar under it. Below 640 px it is a single
  row that scrolls sideways under a fade. `/system` has no sub-tabs and renders the Environment panel
  and Accounts: one sentence for who is signed in and whether GitHub is linked, then the links
  (`/link/github`, `/link/slack`).
- **Theme button:** in the header or the dock, cycles `theme: light` (Day), `theme: dark`
  (Night) and `theme: system` (follows the OS). `web/src/theme.ts` owns the `.dark` class on
  `<html>`; no `prefers-color-scheme` block replaces it.

### Rooms list
Four headed groups (`rooms-list.ts`), in one order: Needs you, Running, Waiting, Finished. An unknown
status waits: nothing is called finished on a guess. A row is two lines at every width: the title, then
the status, the repository, the pull request and the age at the small size. A room that needs you ends
with an outlined link that names the act; the list links to the card and never acts. The page's one
primary act (`ShellOptions.action`) stands in the title row at every width.

### Project page
A project reads from top to bottom (`projectBody`, `projects.ts`): the summary line, what needs you, the
steps, then what is not started.
- **The summary line** ends with the project's one control (`control`, `project-start.ts`): **Start 7 issues, up
  to $35.70** until somebody started it, then **Pause project**, then who paused it, when, and **Resume
  project**. Once it runs, what is spent of the amount stands in the cost's place, with a bar in plain
  `--primary`: the aurora stays the budget's. On a phone the control has a line of its own.
- **A button is there only for who may press it.** One muted line under the summary tells the others who can.
  What costs money says how much on the button, and a Start is blue only while nothing needs the viewer.
- **After a press** the button says what it does, then one line beside it says what changed, or why not and what
  to do next. That line takes the focus once the button is gone, so a held key presses nothing unread. The page
  is not redrawn while a press is on its way. **Stop here** cannot be undone: it asks in place first.
- **What needs you** is one amber banner per act: the act in words, then the issue and how many wait for it,
  and the page's blue answer at its end. So **New task** is a plain button here. An amount used up comes first,
  with **Add $15.30**, then **Stop here** in plain.
- **The steps** are an `<ol>` with one 28 px mark per step on a 2 px line: a green check once the step is
  finished, a blue disc for the first step with work left (`aria-current="step"`), a plain number after it. The
  mark is decorative; the step's `h2`, set as an eyebrow, says the same.
- **A finished step is one line:** its issue, or "3 issues done · $9.20", a fold that opens on them. Finished
  issues of a step with work left go the same way, under its cards.
- **A release is a line between two steps** (`releaseItem`), with a tag in its mark: dashed while there is no
  version, blue while the version's checks run, a red cross when one failed, the green check once it is out. Its
  mark is amber when the viewer can make the release now, and the same ask stands on top as a banner with no
  button: nobody releases from here. In both, a version's name is the link to what GitHub ran for its tag.
- **Every other issue is a card** (`memberCard`): its number (GitHub) and cost, its title (its task, from
  anywhere on the card), then the line that says where it stands. `data-reason` picks the look. An issue that
  waits for its turn (`data-held`) has no fill and an hourglass; the clock is for what waits for a person.
- **Not started** is a group of its own under a line, once the project runs: one button for all of it, and no
  word on a card that the heading says.
- The order and every word come from the broker: the page sorts nothing and explains nothing of its own.

### Plan page
A project before it runs (`/plans/{id}`, `plan-page.ts`): its page's steps, marks and releases, with nothing on
GitHub yet.
- **An issue is one line** of its step (`issueItem`): the repository, the title, then the workflow and the most it
  may cost. It opens on what the issue waits for and on its whole text, so 20 issues stay readable. The repositories'
  names have one width (`--plan-ref`), and the titles line up from step to step.
- **One button says everything:** **Start 7 issues, up to $35.70**, pinned at the foot of the window beside what it
  does, in words. No dialog and no second question. A phone pins the button alone, and the words end the page. In a
  window under 600 px high nothing is pinned.
- **What the press came to** takes the place of those words: "3 of 8 filed" on the way, or what is filed, what stopped
  it and what the next press does. A filed issue's number appears on its line.
- **A choice is sent at once** and draws the plan again. The button waits for the last answer: nobody starts at an
  amount that is changing, and the page adds nothing up.
- It ends on the project's page, in its own place in the history: Back never leads to a plan that is started.

### Options
An **Options** button opens a panel (`disclosure.ts`) for what is set once or rarely; its accessible name
lists what is inside. "More" is the bottom bar's word alone. It is no ARIA menu: it
holds fields and links alike. A filter set there shows in the row as a chip that removes it.

### Folds
Every `<details>` opens from one marker (`summary::before`, `app.css`): a chevron drawn as two
1.5 px strokes in the placeholder ink, pointing at its line while closed and turned down by a
`rotate` when open, over 150 ms only under `prefers-reduced-motion: no-preference` (it simply
appears turned under `reduce`). No glyph (▸), no native triangle, no fold drawn as a bare link: a
step's line, a tool row, a plumbing fold, a brief, Run setup, the session toggle, an approval's
details and the raw log all read alike. A flex summary spaces it with its gap.
A plan in the New task form shows each issue as a fold: the title over its place in the plan
(`2 of 4 · starts after 1`), the text inside. The workflow and Start then never sit under the texts.

### Focus ring
A 2 px solid `--ring` outline with a 2 px offset, so the page colour shows as the gap. A ring
inside a clipping container (the section nav's phone row, the bottom bar, the YAML editor's textarea) insets at
-2 px; each one is named with its reason in `web/test/surfaces.test.ts`. Never a box-shadow ring.

### Status line
A room's status, in the room list and the Now band: an icon in its state's colour, then the
words ("Running — implementer, 13 min"). The icon is aria-hidden; the words say it all. A hidden
twin (`.run-status-live`, a polite status) announces a change of words, never the ticking age.

### Room header
The title strip (`web/src/strip.ts`) reads, top to bottom: a **breadcrumb** (`nav.strip-crumbs`:
project › owner/repo › #N, each a link where the summary carries one, 68 % ink, `›` generated
with empty alt text), the **title** (Heading, one line), then the **Now band**, and nothing under
it: the per-run facts a quiet row used to carry live in the rail (Run setup, Links). Above 640 px
the strip is a subgrid of the header's middle and actions columns: the breadcrumb and title sit
beside the primary nav, and the band spans the whole width under it, the same in every state.
Nothing in the header scrolls sideways.

### Now band
The loudest block on the room page (`.strip-band`): a panel tinted in the status's tone (`--tone`
at 14 % over the header, its 1 px edge at 60 %), its words at full ink. It holds only facts that
change during a run or decide an intervention:
- **State and Now** (`.band-main`): the status line, then what the agent does now, a button that
  jumps to the latest row. The agent's latest sentence leads (body size, 700, one line cut with an
  ellipsis), its running call beside it in mono, then the call's status and age at 68 %; a call
  with no words of its run's agent leads alone, in mono. The button's name stays "Jump to the
  latest activity"; what it shows is its `aria-describedby`. A run that has gone quiet adds "quiet
  for N min" (`.band-quiet`).
- **Next** (`.strip-tail.strip-next`): what the room waits on, its one home. Who acts and what at
  the body size in bold, then "Why: …" at the small size, 68 %; no label, no box (the band is
  the box). It holds only what no Needs-you card holds: what a card holds is the pill's. A closed
  room's line takes the same place.
- **No status line**: the room phase says itself in the status row, muted, with no icon.
- **No run on** (`data-run="off"`): Next leads under the status, and the Now line follows as a quiet
  line, "Last: <the last activity> · 12 d ago", small and regular, wrapping as text.
- **Pull request**: `PR #41` links it among the facts, unless the status line is that link already;
  the rail's edge that names it links it too. A model is the one that served the run, the route it was
  asked for on hover; the route alone reads "asked for …".
- **Facts** (`.band-facts`): one budget meter (the dollars and the tokens, each "used of limit";
  whichever is nearer its limit drives the bar, the share and the tone: `--warning-foreground` from
  80 %, `--band-destructive-text` at 100 %) followed by where it stands in words: "stops when spent" under
  80 %, "close to its limit" from there, "over its limit by <amount>" from 100 %; the merge mode
  as a mode badge (live green, shadow blue, unarmed and gate off muted) with who merges in words
  ("— a maintainer merges", the short form of `policy.how`); then `Needs you · N`, `View only` for
  a watcher who cannot act, and the room's Stop (its two-press confirm), always the row's end, at its right: the budget and the merge mode
  wrap inside their own box first, and the row itself wraps only at 640 px and below. A task that only
  waits for another issue has **Start anyway** before Stop, as tall; Next leaves out the command that
  does the same.
- **On a phone** the facts fold under **Details** (`.band-details`), which still names a budget close to
  its limit or over it. Needs you and Stop stay out of the fold. While something waits for the reader the
  Now line steps aside, the cards come before the Runs & Team strip, and the page opens at its top, not at
  the log's tail: status, card, then content.
At 640 px and below the title and the Now line clamp at two lines. Next and its why are never cut:
they say what the reader has to do.
- **Stop when the header scrolls away** (`pin.ts`): under 960 px of width or 600 px of height, while a
  run is live and Stop is offered, the row that holds Stop stays at the top of the screen:
  `Needs you · N` at the left, Stop at the right, one line of 57 px, nothing else. It is the band's own
  row, never a second Stop. A Stop being confirmed may take more lines. With no run on, nothing stays.
  `pinned.ts` counts the row in `--header-h`, so a jump and the keyboard's focus land below it.

### Rail: path, Run setup, Links
The rail (`rail.ts`, `run-setup.ts`) is the home of the run's shape and configuration, top to
bottom:
- **Path**: the run nodes (the last judge's verdict on its node, the PR beside its run), then the
  steps after them as the Workflow card's Will run line says them: the milestones reached, then CI
  between the last judge and the merge, then the merge carrying the merge mode as a pill in the
  band chip's words and colours (live green, shadow blue, unarmed and gate off muted). Steps read
  in nouns, never a raw phase (`flow.ts railSteps`): `CI`, `maintainer review`, `merged`, and
  the one the task stands at adds `· waiting`, at full ink with a ringed dot; to come, dashed in
  the plan's colour, with "— to come" for assistive tech. A planned run's node takes the focus
  (`aria-disabled`, not `disabled`: it says what is planned, and `[` / `]` reach it) and its click
  does nothing. A node's hover card (start, end, tool counts, models, steers) opens on focus too,
  its button's `aria-describedby`.
- **Evidence** (`renderEvidence`), when the summary has it.
- **Run setup** (`details.run-setup`): one disclosure, its line "Run setup · <workflow>". Closed
  while a run is on (the path and the transcript are what a reader watches), open when none is
  (how the task was set up is what the next decision rests on); a reader's own toggle stands until
  a run starts or ends. It holds the Workflow card (name, Will run, cost ceiling, How it was
  chosen), the merge policy fold, then the run (`Run` or `Last run`: its id in mono, model,
  effort), the data class in words ("public — the runs may use external model providers"), who
  drives (Names, below), the skills each run loaded (ids
  in mono, their `Stop offering <skill>` buttons, secondary) and the lessons recalled; a run that
  recalled none says nothing, and none at all renders no lessons block.
- **Links** (`section.rail-links`, fixed): the issue, the PR, a routine without a Workflow card,
  and the operator's dashboards in one line, each a new tab with no referrer, https only.
The rail shows whenever any of these has something to say, even with no path drawn.

### Ended room
- What the column shows is chosen once, when the page has the state, its history and the summary
  (`ended.ts`, `data-show`). Until then three grey message shapes stand in its place. A live room
  opens on its log at the first frame.
- An ended room opens on the **Outcome** card (`outcome.ts`) and one closed row per run
  (`run-list.ts`), with what people said and decided between them. The log is folded behind "Show the
  whole log". Ended means no run is on and nothing more comes until a person acts.
- The Outcome holds the broker's facts only, and leaves out what it does not know. An agent's words
  stand under "The implementer reports", never under Result. An App that merged reads as Maku.
- The page never folds a log someone reads: a run that ends puts the Outcome above it. A new run hides
  the Outcome and shows the log.
- A run's row opens the run view. A second transcript is never built.
- A run opened over the room adds one history entry, so Back returns to the room, where the reader
  stood. A reload, or Back from another page, returns to the row last read (`place.ts`, kept in the
  tab). A link that names a place in the room wins over it.

### Transcript
At its top a segmented control (`transcript-view.ts`, legend "Transcript view") picks how it
reads, kept in `localStorage` (`maku.transcript.view`); `e` toggles it when focus is in no text
field (a radio or a button is not one), the new view announced politely.
- **Narrative**, the default: the prose, human messages, handoffs, verdicts and failures, every
  step folded to its one line (`Ran 3 commands · 1 rejected · 15 s`); a failed step opens itself,
  a running one says so in the live tail. It leaves out boilerplate (`data-boring`: the harness's
  "…the agent started working." note, the broker's "Skills offered to …" line), plumbing rows and
  their "N changes" folds, and a step of plumbing alone.
- **Activity**: every step open, every row shown, each message with its head and time.
- **One head per run**: a message from the same actor in the same run as the message before it,
  with only calls, plumbing or boilerplate between, continues it (`data-cont`): in Narrative its
  name, glyph and time are for assistive tech only; a chip (delivery, verdict) keeps the head.
- **A head** is the actor's mark, then its name (`role · id`, or "you"), then its time. The mark is
  the role's glyph from the rail (`glyphs.ts`: tools for the implementer, an eye for the reviewer, …),
  a person for a human, a branch for a system actor such as the factory, 16 px in muted ink. Never
  a colour square: the state palette is the page's only colour, so an actor in pink read as a failure.
- A call whose run ended with no result reads "no result recorded" beside a still circle, never a
  spinner, and its step's line "Ran 3 tool calls · 1 without a result".
- A step's line has no duration under 1 s, and its duration sits beside the line after a visible
  separator, never at the far edge.
- A log the page opened past its first event says so at its top, "418 earlier events not shown", with
  **Load them**: they load above, in a block of their own, and Follow goes off.
- Briefs (Task snapshot, Run brief) stay folded to their first line in both views.
- **Stick to latest** (`follow.ts`, `f`): a toggle beside the view's, drawn as its raised segment with a
  drawn check while on. On by default while a run is on, set again when a run starts or ends; on,
  each new row keeps the window at the bottom (at once, never a smooth scroll, coalesced to one per
  frame). Scrolling up more than 48 px from the bottom turns it off by itself; scrolling back to the
  bottom turns it on again, unless the reader turned it off by hand, or an approval's link put the
  reader on its card. While off, the rows that arrive are counted on a chip, "N new below" (Signal
  Blue pill, a down chevron), held above the dock at the foot of the transcript's column by a
  zero-height sticky box so it moves no row; it jumps down (smooth, at once under reduced motion)
  and turns it back on. The history the page loaded, up to the first state frame's mark, is
  never new below; a reconnect resends nothing the reader had, and what it missed while away is.
- **For assistive tech** the transcript is a `role="log"` named by its h2 "Transcript" (visually
  hidden), its own announcing off: left polite, every tool row would be read. A polite region
  (`announce.ts`) says the agents' new prose and other people's messages, "implementer: …" cut at
  160 characters, at most one every 2 s, the latest one winning; never a tool row, plumbing, the
  replayed history or the viewer's own message, and never the status (the band's twin says it).

- An agent's headings start at `h3`, their order kept, so they never join the page's own outline.
- On touch each message has one "⋯" button that opens its acts ("fork here", "Remember this"); with a
  mouse they show on hover and focus. A touch screen shows no keyboard hints.

### Cloud checks

- One row per check (what it reads, its target and environment), never one card per result: the latest
  result in words and its hour, its button, and the earlier results behind "1 earlier result".
- The panel stands under the decision cards, on the log's edges. It is one closed line ("Cloud checks ·
  2 checks, nothing abnormal · last 17:14") and opens by itself only when a request waits for the
  viewer, a check is running, or a latest result is abnormal: every status but normal, passed, no
  changes and no data. Rows stand in that order.
- Only a request that waits for the viewer has a primary button. "Check again" and "Request a check"
  are secondary, and "Stop this check" ends one.
- Progress and refusals are said in the row that was pressed. Identifiers and digests stay in Details.
- A list that cannot be read says so with Retry; a refused one shows nothing at all.

### Keyboard
The room page's single keys (`shortcuts.ts`), none with Ctrl, Meta or Alt (Shift is how `?` is
typed), none while focus is in a text field, a select or an editable element, none inside an open
dialog. Each control a key works names it in `aria-keyshortcuts`:
- `n` jumps to now, the Now band's row (`.now-link`), or opens an ended room's folded log; `f` toggles Stick to latest; `e` toggles Narrative and
  Activity (`transcript-view.ts`).
- `[` and `]` move the focus to the previous and next run on the rail's path (`railpane.ts step`),
  never into the run's view; from outside the path the first press lands on the run the transcript
  is at, else the live one. Below 1100 px they open the drawer first.
- `/` focuses the message box; `?` opens the list, a native modal `<dialog>` in the card's dress
  that Esc closes. A quiet "Shortcuts ?" button at the end of the transcript's head opens it too.

- **Skip links**: the page's first three Tab stops, each drawn only while focused, at the top left
  in the card's dress: "Skip to main content", "Skip to the transcript" (its h2) and "Skip to the
  message box". A click moves the focus and leaves the URL's hash alone: the room reads it.

### Outline
Under the title's h1, each region the reader moves between is an h2 that keeps its look: Needs
you (its words follow what waits), Transcript and the rail's Path (both visually hidden: the
controls and the nodes say them to the eye), Run setup (inside its `summary`) and Links. Inside Run
setup, Run skills and Repository lessons are h3s drawn as the bold lines they were.

### Motion
Motion is evidence of life. The room page's working animation runs only while the socket is live,
an agent runs, and the newest room event is younger than `QUIET_AFTER_MS` (2 min,
`web/src/liveness.ts`, a pure function of an injected clock); the band and `.room-body` carry it as
`data-pulse="on"`. Otherwise everything stands still and the band says "quiet for N min".
- **Sonar** (`.run-status-icon::after`): a 1.5 px ring leaves the running dot, scale 1 to 2.8 and
  opacity .8 to 0 over 2 s.
- **Sheen** (`.now-text::after`, above 640 px): see the One-Gradient Rule; 3.2 s, a 30 % rest.
- **Live tail** (`chat.ts liveTail`, `.live-tail`): the transcript's last line while an agent
  runs, "implementer · running `<call>` · 12 s" beside the spinner, replaced as events arrive,
  emptied when the run stops. `aria-hidden`: the band's button and the status twin already say it.
  It steps aside while the running call's own row, spinner and all, is the transcript's last
  visible row (`lastVisibleSeq`); folded, or with rows after it, the tail says it at the end.
- **Rail** (`.rail-node[data-state="live"] > .rail-button::after`): a 2 px ring at the lane's 45 %
  fades in and out over 2.4 s.
- **Spinners**: a running call's row and the live tail stop turning once the pulse is off.
Under `prefers-reduced-motion: reduce` none of these move: the dot is static and only the ages
tick.

### Copy
`copyButton` (`web/src/copy.ts`): "Copied" for 2 s, only once the clipboard took the text, else "Copy
failed: select the text". One polite live region says the same.

### Confirmations
An act that is hard to take back, or that spends, asks in the page: `askInPlace` (`web/src/confirm-box.ts`)
puts a box where the button was. It says what will happen and what it may cost, then Confirm and Cancel. It
never times out; Escape cancels; a refusal is said in the box, which stays open. Focus goes to its first
field, else to the box, never to Confirm. A stop in a live room keeps its two presses: it must be quick.

### Page shell
Every page but the room is `mountShell` (`web/src/shell.ts`): the breadcrumb in the header, the title, the
section's tabs, one sentence with a docs link (`intros.ts`), then main. The tab reads "Page · Maku", with
"(2) " first when something needs you; a room's says its status in words.

### Theme
`/assets/theme.js` (`web/src/theme-boot.ts`) sets the theme before the stylesheet, so no page flashes. The
choice is also a cookie, `maku-theme`, sent to the account pages only; they accept its three values.

### Install warnings
One line above every page but the room, `role="status"`, that opens on each warning.

### Loading, empty, failed
The shell stays around each (`web/src/states.ts`): `loadingSkeleton` says what is loading; `emptyState`
says what the thing is and how to get one; `renderFetchError` is the message beside a real Retry button.

### Refresh
A refresh leaves an unchanged block alone, and redraws a changed one through `keepPlace` (`web/src/keep.ts`),
which keeps its folds and its focus; a row that can move carries `data-keep`. A block with an open
confirmation, form or typed text is not redrawn under the reader.

### Filters
A filter lives in the address: `readQuery` and `syncQuery` (`web/src/query.ts`), so a reload, Back and a
shared link keep it.

### Reasons and refusals
A code never reaches the reader alone: `reasonText` (`web/src/reasons.ts`, generated) says it, from the
factory's table or from `refusals.ts`; one it has no words for reads "Something this page does not know
(code)". `test/refusals.test.ts` reads the Go that sends the codes and fails on one without words. A model
provider's error is a sentence, with its own text folded under "What it said".

### Links out
`outLink` (`web/src/links.ts`): a new tab, `↗` after the label, "(opens in a new tab)" in its name. A URL
that is not https stays text.

### Words
One word for one thing, whatever the wire calls it:

| Say | For | Not |
|---|---|---|
| policy | a repository's merge policy (`class` on the wire) | class |
| rule | an approval saved for the same files (`grant`) | grant |
| Pause updates | stopping a page's own refresh | Pause |
| Pause | stopping a routine | |
| workflow | the agents a task runs (`profile`) | profile |
| maintainer | who may write to the repository on GitHub | admin |

### What is announced
A live region is written only when its words change, and holds only news: a failed refresh, never the time
of one. A greyed control says why in visible text beside it. A control's name starts with its visible
label; one that repeats in a list adds which one ("Stop L-12").

### Names
A person is `personName` (`web/src/person.ts`): "you", else `@login`, else the first four characters of the
id. The kind a principal starts with (`human:`) is never shown; the whole id is the title, and sits beside
a cut one for assistive technology. A login can arrive after the row: `namePeople` renames what is drawn.

### Dates and durations
A date has one absolute form, in the reader's zone: `25 Dec, 08:15`, with the year when it is not this
one (`absoluteTime`, `web/src/format.ts`). `timeText` is what a page shows: a past instant is relative
with the absolute form on hover, a future one absolute. A message shows its clock time, and the first
message of a day names that day above it (`setDay`). Where the hour is noise, a routine's last check, `dayAgo`
counts calendar days: `Today`, `Yesterday`, `3 days ago`, then the date. A schedule written in UTC also says the reader's
time. No other file formats a date
(`web/test/one-form.test.ts`). Money is `usd(microUSD)`: `$1,234.57`, and `under $0.01` for a smaller
amount that is not zero. A count and its noun go through `plural`: `1 file`, `17,976 files`.

Durations have one helper per language: `web/src/duration.ts` (`span`, `ago`) and
`internal/summary/duration.go` (`Span`, `Ago`, which `internal/roomview` wraps), both tested
against `internal/roomview/testdata/durations.json`.
A span is the two largest units, a zero second unit left out: `40 s`, `12 min`, `5 h 47 min`,
`37 d 17 h`. A past instant is its largest unit plus `ago` (`12 min ago`, `37 d ago`), and
`just now` under a minute. On the web the words sit in a `<time datetime>` with the absolute
form on hover (`timeEl`). Never a third formatter. A span under a second is left out, not "0 s": a step's
line, the live tail's age and a sandbox check's time (`evidence.ts`) say none.

## Do's and Don'ts

### Do:
- **Do** add a colour through a semantic token in both `:root` and `.dark`, and pin its pair in
  `web/test/contrast.test.ts` first: 4.5:1 for text, 3:1 for a border, an icon, an input
  boundary or the focus ring. The test is the gate; a pair that fails gets a derived token.
- **Do** say every state in words as well as in colour.
- **Do** keep a `title` for the pointer only: what it says is also visible, in an
  `aria-describedby`, or beside it in an `.sr-only` span (the status line's raw phase, View only's
  role, a cut actor id).
- **Do** set code, ids, times and counters in `--font-mono` with tabular numerals.
- **Do** animate with opacity and transform only, 150 to 200 ms ease-out (the looping liveness
  signals under Motion run 2 to 3.2 s, gated on the pulse). Gate motion on
  `prefers-reduced-motion: no-preference`, or cancel it in a `reduce` block (the file does both:
  the press scale and the rail sit inside `no-preference`, `settle-in` and the settings-card lift
  are cancelled under `reduce`); under reduce, nothing moves and marks simply appear. Hover may fade a colour or the hover ring over 150 ms.
- **Do** use the theme's `accent-color` and selection tint; they come from `--primary`.

### Don't:
- **Don't** draw a side stripe (a coloured `border-left` or an inset bar) on a card, a row or a
  list item: tone the card's own 1 px border or the status icon. The stripes that ship, and
  stay:
  - the approval and need bar: 3 px `--warning-border`, a `::before` drawn straight between the
    16 px corners (the owner's choice, #345);
  - the rail's lanes: `.rail-button`, 3 px in the lane's colour,
    muted to 70 % over the card once the run ends, dashed for a planned step;
  - the step thread: `.step-calls`, a 2 px hairline (pink-tinted when the step failed) that ties
    a step's calls together.
- **Don't** add a font size, a font family literal or a second gradient.
- **Don't** put literal white text on an accent, or a colour outside the tokens.
- **Don't** use emoji; icons are 1.5 px-stroke line SVGs in one ink (2.5 px on bold Send).
- **Don't** give a card a shadow, or nest a card in a card.
- **Don't** transition `background` or a layout property on hover; fade a layer's opacity instead.

## Recommendations & the bell

Recommendations stay quiet beside Maku's main workflow: one line under an ended task's
outcome (`.advice`), one line at the bottom of the **New task** form (`.new-task-tip`; with the
plan when the repository is on **Auto**), and a bell
icon (`.bell`) immediately before the theme toggle (and inside **More** on a phone). The bell is
hidden until the person has a tip or a problem of theirs repeats, carries no numeric badge (only a
dot for what they have not seen), and keeps the two switches at the bottom of its panel as well as on
`/system`. It holds one line per problem that repeats, with a link to the repository's suggestions,
then the person's own tips: **Open**, then **History**. Its place in the header is kept from one page
to the next, so that it moves nothing when it comes.

What would help a whole repository is on that repository's **Suggestions** tab, read when it opens:
one block per kind, always in the same order, one card (`.rec-card`) per suggestion, one main button
at most. A block appears once those above it have their answer, so nothing moves under the pointer.
What a press did is said where its card was; only maintainers see **Dismiss**, and it hides the card
from everyone.

A press that fails leaves the item in place and says so inline in `--destructive-text`; a press
that works moves the focus to the status line. The question starts with its reason. In **More** the
bell shows its name, and the menu scrolls when it is taller than the screen.

A routine worth setting up is one line above the Routines list (`.routine-suggestion`), one at a
time, for who can act on it, and a card on the repository's **Suggestions** tab.
