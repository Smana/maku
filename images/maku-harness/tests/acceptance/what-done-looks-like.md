## What is wrong

In the Maku web UI Rooms list, clicking the **Status** column header does not sort rows.

## What done looks like

- Clicking the **Status** column header visibly sorts room rows by severity ascending on first click and descending on second click.
- Unit/DOM tests in `web/test/rooms-sort.test.ts` and `web/test/view.test.ts` cover it, and `task ui:test` + `task ui:check` pass (rebuild `internal/humanapi/ui/dist/` with `task ui:build`).

## Likely files

- `web/src/rooms-table.ts`
