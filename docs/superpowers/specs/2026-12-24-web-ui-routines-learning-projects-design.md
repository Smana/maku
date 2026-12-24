# Web UI 6: routines, learning and projects

**Status:** design. **Programme:** [web UI improvements](2026-12-24-web-ui-improvements-design.md). **Plan:** [plan](../plans/2026-12-24-web-ui-routines-learning-projects-plan.md).

**Goal:** a routine that works looks alive, and each page starts with what a person came to do.

## Routines

| # | Requirement |
|---|---|
| R1 | One table: routine and repository, mode, last check, next check, 14 days, menu. On a phone each row stacks |
| R2 | Last check says what happened: "Today, nothing to do", "2 days ago, opened #41", "Skipped: a pull request is still open". It needs an optional `lastCheck` (time and reason) on the overview, from the records the detail page already reads |
| R3 | Run now asks in the row: mode, ceiling, Confirm. The unlabelled mode select is gone. Pausing or running updates that row in place and keeps focus |
| R4 | A reader without write access sees one line saying who can run or pause |
| R5 | A routine with a missing field shows its row with that value left out, never a blank page |
| R6 | Row buttons share one size |

## Catalog and editor

| # | Requirement |
|---|---|
| R7 | The catalog is a list: name, what it does, what it needs, ceiling, Enable. Details open in place and show only what differs from the defaults |
| R8 | Where Git manages the install, the editor's first line says "You will get a YAML change to commit" |
| R9 | The editor shows five fields: schedule, mode, daily limit, open pull requests, instructions. Advanced opens by itself only when a value differs from its default, and shows only the fields that routine's probe reads |
| R10 | Fields are as wide as their content. Durations accept and show "1 d" |

## Learning

| # | Requirement |
|---|---|
| R11 | Order: Teach a lesson, active lessons, "Stopped (9)" folded. One line of facts per lesson; "Updated" only when it differs from "Taught" |
| R12 | Editing keeps typed text until Save or Cancel, and one row's change never rebuilds the others. Names carry the lesson's id |
| R13 | A lesson's text shows `<script>` as typed, still as text. Find where it is escaped twice first |

## Projects

| # | Requirement |
|---|---|
| R14 | The empty page says what a project gives you, shows the label to use with a Copy button, and hides the table and refresh controls. It shows the configured label only if the broker exposes it, else it links the docs |
| R15 | A sync updates the "last synced" line alone: focus and folds stay |

## Tests

- R2: a check that found nothing, one that opened a pull request, a skip, and none yet.
- R9: a routine at its defaults opens with Advanced closed.
- R5: an overview row without `sparkline`.
