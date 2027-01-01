// SPDX-License-Identifier: Apache-2.0

import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { rowCells, sortRooms, statusLineOf, type RoomRow } from "../src/rooms-table";

const base = { owner: "", driver: "", dataClass: "internal", lastSeq: 1, phase: "Active" };
const rows: RoomRow[] = [
  { ...base, id: "aaaaaaaa", repository: "o/zeta", issue: 579, pr: 580, title: "Fix the install link", lastEventAt: "2026-11-26T09:00:00Z",
    status: { kind: "running", icon: "●", text: "Running — implementer, 20 s" } },
  { ...base, id: "bbbbbbbb", repository: "o/alpha", issue: 12, title: "Rooms sorting", needsYou: 1, need: { kind: "question", id: "n", what: "q" } },
];
const now = new Date("2026-11-26T10:00:00Z");

describe("rooms-table.ts", () => {
  it("holds the rows' order and words", () => {
    expect(sortRooms(rows).map((r) => r.id)).toEqual(["bbbbbbbb", "aaaaaaaa"]);
    expect(rowCells(rows[0], now)).toMatchObject({ needs: "", task: "#579 Fix the install link", repo: "o/zeta", phase: "Active", pr: "#580", id: "aaaaaaaa" });
  });
});

describe("statusLineOf", () => {
  it("shows the status words with the raw phase as the tooltip, and the phase chip without a status", () => {
    const line = statusLineOf({ kind: "running", icon: "●", text: "Running — implementer, 20 s" }, "Implementing");
    expect([line.className, line.dataset.kind, line.title]).toEqual(["row-status", "running", "Implementing"]);
    expect(line.querySelector(".row-status-words")?.textContent).toBe("Running — implementer");
    const chip = statusLineOf(undefined, "Open");
    expect([chip.className, chip.textContent, chip.title]).toEqual(["chip chip-phase", "Open", ""]);
  });
});

it("the Rooms list and its rows are rooms-list.ts's: view.ts builds no table", () => {
  const src = readFileSync(join(__dirname, "../src/view.ts"), "utf8");
  expect(src).toMatch(/renderRoomList\(list, /);
  expect(src).not.toMatch(/createElement\("(table|thead|tbody)"\)|el\("table"/);
});
