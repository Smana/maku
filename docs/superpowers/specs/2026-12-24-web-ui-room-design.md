# Web UI 3: the room page

**Status:** design. **Programme:** [web UI improvements](2026-12-24-web-ui-improvements-design.md), decisions U1 and U2. **Plan:** [plan](../plans/2026-12-24-web-ui-room-plan.md).

**Goal:** within one screen, a reader knows what happened, what waits on them, and what each answer starts and costs.

```mermaid
flowchart TD
  open["Open a room"] --> live{"Is a run on?"}
  live -->|yes| log["Status, decision card, live log"]
  live -->|no| ended["Status, decision card, Outcome, one row per run"]
  ended -->|"press a run"| run["That run's log"]
  ended -->|"Show the whole log"| log
```

## Composer

| # | Requirement |
|---|---|
| M1 | At rest: one line holding the text field and the connection state, about 56 px on desktop and 60 px on a phone (today 206 and 304) |
| M2 | It opens on focus, on `/`, with a restored draft, and on "Use as agent note". It stays open while it holds text, a send in progress, an error or a receipt |
| M3 | It closes on Escape or a press elsewhere, only when empty, and only after that press has landed. It is always the same text field |
| M4 | Open: label and hint share one line, "Next run" is hidden when it is the only choice, Session sits beside the connection state |
| M5 | When the dock changes height while Follow is on and the page is at its end, the page returns to its end |
| M6 | While a run is live, Stop stays visible (U2). Where the header scrolls away (under 960 px wide or 600 px high), the band's row with Stop and Needs you stays at the top of the screen, one line. On a phone, Interrupt appears when the composer is open |

## Decision card

| # | Requirement |
|---|---|
| M7 | One card for every state that waits on a person. The heading is the question; one blue primary; the others secondary; pink only for acts that destroy |
| M8 | Under each act that starts a run: what starts, and its ceiling when the broker knows it. With no ceiling it says "cost not known", never nothing |
| M9 | The equivalent GitHub comment is folded under "Do it from GitHub". The band never tells a reader to type a command that a button on the page performs |
| M10 | Send is secondary while no run is on. A skip link "Skip to what needs you" exists when a card does |
| M11 | "Take over" replaces "take", with one sentence: what stops and how to give it back. Stop shows only while something can be stopped |

## Ended rooms

| # | Requirement |
|---|---|
| M12 | An Outcome block above the log: **Result**, **Pull request**, **Checks**, **Cost**, **Why it stopped**. It uses only facts the broker holds; a missing fact is left out. An agent's sentence is labelled "The implementer reports" |
| M13 | Merged: when, and by whom. The factory already records the merger; an optional `mergedBy` joins the task facts and the summary. Rooms merged earlier leave it out. "Merged by Maku" is said only when the facts carry `mergedHow`, which the factory sets for its own merges alone; another App is named from its login ("Merged by renovate") |
| M14 | One closed row per run: role, duration, tool calls, failures, verdict, cost. It opens the existing run view. People's messages and decisions appear between the rows, in time order |
| M15 | "Show the whole log" shows today's log. A link to an event, `n`, or a rail link opens the log or the run that holds it |
| M16 | The view is chosen when the page opens. A run that ends while someone reads shows the Outcome block and leaves the log open; a new run hides the block |

## Cloud checks

Added after the review, from a room that used them. Since #1151 each result shows its time, results are listed newest first, and a finished request is no longer shown. Each result is still its own card, so the panel grows by one card per run above the log.

| # | Requirement |
|---|---|
| M23 | One row per check (operation, target and environment), not per result: its latest result, the time, and its button. Earlier results fold into that row, newest first |
| M24 | The panel sits under the decision card and lines up with the log. It is one closed line ("Cloud checks · 2 checks, nothing abnormal · last 17:14") unless a review waits for the viewer, a check is running, or a latest result is abnormal. Abnormal is every status but normal, passed, no changes and no data. The line still counts "no data" results |
| M25 | Order: reviews that wait for the viewer, running checks, abnormal results, the rest |
| M26 | The operation reads as words ("Run infrastructure plan", never `infra.plan`), people as `personName`, states in words. An unknown operation or state goes through `reasonText`. Identifiers, digest and exact expiry stay under Details; the row says "Expires in 12 min" |
| M27 | Only a waiting review has a primary button. Running a check is secondary. When a check needs an approval, its button says "Request a check" and the row says who may approve. "Cancel" becomes "Stop this check" |
| M28 | Progress and refusals appear in the row that was pressed, in words. A failed list read (a 5xx or no network) says so with Retry. A 403 or a 404 still shows nothing, so no target is revealed |
| M29 | A refresh keeps open folds and focus. A change of viewer or driver still drops every signed preview at once |

No change to who may run, approve or stop a check, nor to the signed previews: the page only arranges what the broker sends.

## Reading the log

| # | Requirement |
|---|---|
| M17 | Opening a run adds a history entry, so Back returns to the room. Reload and Back restore the last row read |
| M18 | The two "Follow" buttons become "Notify me" and "Stick to latest". "live" becomes "connected" |
| M19 | The pull request is a link in the band and on the rail. Model names show the served model, with the requested route on hover |
| M20 | Decisions read as sentences ("@lea approved a push · 10:42"). Headings inside agent text start at `h3` |
| M21 | On touch, "fork here" moves into a per-message menu. Keyboard hints hide on touch devices |
| M22 | A refused team comment says so beside its own Send, and its draft survives reload. |

## Changes to `web/DESIGN.md`

Send's two-line resting height; the Now band's "No run on"; the Primary and destructive rules; the two Follow names.

## Not included

- Files and lines changed in the Outcome block: the summary does not hold them, and the pull request does.
- A model-written summary of a run.

## Tests

- M1 to M5: the prototype's cases as vitest cases, then a browser check on the preview's running and ended rooms, desktop and phone.
- M12 to M16: fixtures for merged, escalated, stopped, and closed with no run.
- M23 to M29: the same check run twice, a pending review, an abnormal result, a viewer change with a fold open, and each failed read.
- M13: an old log without `mergedBy` still renders.
