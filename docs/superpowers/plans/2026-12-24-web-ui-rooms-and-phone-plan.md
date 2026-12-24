# Web UI: Rooms List and Phone Shell Implementation Plan

**Goal:** The list opens on what waits for you, and a phone shows content first.

**Spec:** the rooms list and the phone, L1 to L14.

**Constraints:** no framework and no new dependency; new wire fields are optional; nobody gains or loses a right; the list links and never acts; the bundle is rebuilt once, last.

## Pull requests

| Branch | Base | Holds |
|---|---|---|
| `phone-room` | the room page | L1 to L14: the list and the phone shell first, then the room on a phone |

## Requirements

| Requirement | Commit | Test |
|---|---|---|
| L1 groups | `5692e00e` | `rooms-list.test.ts`: `groupOf` (every status kind, an unknown one), `renderRoomList` |
| L2 two lines | `5692e00e` | `rooms-list.test.ts`: `roomItem`; `layout.test.ts`: "shows a room's row whole at every width" |
| L2 pull request link | `a4f6e134` | `TestRoomListCarriesTheTask` |
| L3 the act, as a link | `5692e00e` | `rooms-list.test.ts`: `roomAct`, "only ever links: an act is no button" |
| L4 title row, one menu | `5692e00e` | `shell.test.ts`: "puts the page's one primary act in the title row"; `view.test.ts`; `disclosure.test.ts` |
| L5 Open and Closed | `5692e00e` | `view.test.ts` |
| L5 how a room ended | `1a11a812` | `TestClosedLineSaysWhoStoppedItAndWhy`, `TestAClosedRowSaysHowItEnded` |
| L6 `j`, `k`, Enter | `5692e00e` | `rooms-sort.test.ts`: "the list's keys" |
| L3 the link lands on its card, late too | `7cd80d60` | `landing.test.ts`; `room.test.ts`: "a rooms list link" |
| L6 "Next waiting room" | `b1375cc7` | `nextroom.test.ts`; `room.test.ts`: "offers the next waiting room once" |
| L7 50 rows, need in the address | `5692e00e` | `rooms-list.test.ts`: "shows 50 rows of a group"; `view.test.ts` |
| L8 example and promise | `c6faa7f2` | `newtask.test.ts`: "gives an example, and says that nothing runs before the review" |
| L9 focus, out of date, room link | `c6faa7f2` | `newtask.test.ts`: "from the request to its room", "still knows after a reload" |
| L10 New room | `3d086b9e` | `view.test.ts`: the new room form; `rooms-sort.test.ts`: "opens New room from Options" |
| L11 the two bars | `95c75a2f` | `bottombar.test.ts`; `shell.test.ts`: "leaves a phone's bottom bar out for a page that says so" |
| L12 no bottom bar in a room, the way back | `be33595a` | `bottombar.test.ts`: "mountRoomBack"; `layout.test.ts`: "gives a room its way back" |
| L13 status, card, content; Details | `a08f7de5` | `strip.test.ts`: "the band's facts fold on a phone"; `room.test.ts`: "opens on a phone at what waits for the reader" |
| L14 safe areas, last row | `95c75a2f` | `layout.test.ts`: "a phone's bars", plus the browser check |

## Tasks

1. **The pull request on a row, `a4f6e134`.** `internal/humanapi/rooms.go`: optional `prURL`, built from the repository and number the row already has, after the row's own read gate.
2. **How a closed room ended, `1a11a812`.** `summary.ClosedLine(in, by)`; `closedlist.go` fills `status`. The closer is named only when the broker already holds their login.
3. **The grouped list, `5692e00e`.** New `rooms-list.ts` (`groupOf`, `roomAct`, `roomItem`, `renderRoomList`, `moveRoom`) and `disclosure.ts`; `view.ts` toolbar; `ShellOptions.action`. The sort is a select of six orders in Options.
4. **New room, `3d086b9e`.** One name, visible labels.
5. **New task, `c6faa7f2`.** `newtask.ts`; `offerTaskRooms(form, rows)` links the room from the list's own refresh, with no request added.
6. **The phone shell, `95c75a2f`.** New `bottombar.ts`; `mountNavLinks` shares the install's gating with the header; `ShellOptions.bottomBar: false` turns the bar off. The needs count is read once, and only on a phone.
7. **The list's menu, `54496876`.** "Options", so a phone has one "More".
8. **The landing, `7cd80d60`.** New `landing.ts`: tried until the card is there, given up when the reader scrolls, types or presses.
9. **The next room, `b1375cc7`.** New `nextroom.ts`: `GET /api/needs` after an accepted act, the first item of another room.
10. **The way back, `be33595a`.** `mountRoomBack` in `bottombar.ts`, one count reader for both bars.
11. **The room on a phone, `a08f7de5`.** `strip.ts` folds the facts; the strip of runs stands after the cards; the page opens at its top while something waits.
12. **The bundle, `ad00f622`.**

## Checks

Type check, the full UI suite, lint, docs, names, vocabulary, claims, and the Go packages `humanapi`, `summary` and `maku`. Browser: zero, a few and 120 rooms at 320x640, 390x844, 768, 959 and 1440: no sideways scroll, the last row clear of the bar. A live room with a card, a plan waiting, an ended room and one with nothing waiting at 320x640 and 390x844: Stop pressable at the top, middle and end of a live run; the primary act on the first screen at 390x844.

Not run: envtest, the reconciler suite, `task check`.
