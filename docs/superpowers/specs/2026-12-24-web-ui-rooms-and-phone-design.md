# Web UI 4: rooms list and phone shell

**Status:** design. **Programme:** [web UI improvements](2026-12-24-web-ui-improvements-design.md), decision U3. **Plan:** [plan](../plans/2026-12-24-web-ui-rooms-and-phone-plan.md).

**Goal:** the list opens on what waits for you, and a phone shows content first.

## Rooms list

| # | Requirement |
|---|---|
| L1 | Four headed groups in this order, empty ones hidden: **Needs you**, **Running**, **Waiting** (open, on someone or something else), **Finished**. The chosen sort applies inside each group |
| L2 | A row has two lines: `#949 title`, then status · repository · pull request · age. The pull request is a link. The room id moves to the title's tooltip. The same row serves every width |
| L3 | A row that needs you names the act ("Review", "Answer", "Retry") in a link to that room's decision card. The list never performs an act |
| L4 | New task sits in the title row at every width. Below: Open or Closed, Mine, repository, search. Refresh and the rarer entries share one menu |
| L5 | Open and Closed are two views in one segmented control. Closed rows keep a full status ("Stopped by @smana, budget spent") |
| L6 | `j`, `k` and Enter move through the list. After an act in a room, "Next waiting room" appears while another room waits |
| L7 | A group shows 50 rows, then "Show 50 more". The need filter is in the address |

## New task

| # | Requirement |
|---|---|
| L8 | The placeholder is an example, and a line under Plan says "You review the issue before anything runs" |
| L9 | The plan takes focus when it arrives. An edit after planning marks it out of date and disables Start. After Start, the page links the task's room, or the list until the room exists |
| L10 | "New room" is the one name for that act, with visible labels |

## Phone shell, 640 px and below

| # | Requirement |
|---|---|
| L11 | A 56 px top bar: mark, page title. A bottom bar: Rooms with its needs count, Routines, Policies, More. More holds Projects, Learning, System and the theme. A section the install does not enable is not shown |
| L12 | Inside a room the bottom bar is hidden, because the composer sits there. The top bar has a back link to Rooms, with the needs count |
| L13 | In a room: status, decision card, then content. Budget and merge facts fold under "Details". At 390x844 the card's primary act is visible without scrolling |
| L14 | The bars respect `safe-area-inset`, and the page's last row is never under them |

## Notes

- L2 needs an optional `prURL` on the room row. An older broker leaves the number as text.
- The needs count comes from `GET /api/needs`, read once per page load. On failure the bar shows no count.
- `web/DESIGN.md` changes: Navigation, Now band, Status line.

## Tests

- Grouping: a table over every status kind, unknown kinds included; an unknown kind goes to Waiting.
- L13: a browser check on the preview at 390x844 and 320x640.
