// SPDX-License-Identifier: Apache-2.0

import { readFileSync } from "node:fs";
import { join } from "node:path";
import { afterEach, describe, expect, it } from "vitest";
import * as table from "../src/rooms-table";
import { DEFAULT_SORT, renderRoomsTable, roomRow, rowCells, sortRooms, statusCell, type RoomRow, type RoomSort } from "../src/rooms-table";
import * as view from "../src/view";

const base = { owner: "", driver: "", dataClass: "internal", lastSeq: 1, phase: "Active" };
const rows: RoomRow[] = [
  { ...base, id: "aaaaaaaa", repository: "o/zeta", issue: 579, pr: 580, title: "Fix the install link", lastEventAt: "2026-11-26T09:00:00Z",
    status: { kind: "running", icon: "●", text: "Running — implementer, 20 s" } },
  { ...base, id: "bbbbbbbb", repository: "o/alpha", issue: 12, title: "Rooms sorting", needsYou: 1, need: { kind: "question", id: "n", what: "q" } },
];
const now = new Date("2026-11-26T10:00:00Z");

describe("rooms-table.ts", () => {
  it("holds the rows' order, search and cells, and view.ts still exports the same values", () => {
    for (const name of ["DEFAULT_SORT", "isDefaultSort", "matchesQuery", "nextSort", "readSort", "rowCells", "SORT_COLUMNS",
      "SORT_STORAGE_KEY", "sortRooms", "STATUS_SEVERITY", "storeSort"] as const) {
      expect(table[name], name).toBeDefined();
      expect(view[name], name).toBe(table[name]);
    }
    expect(sortRooms(rows).map((r) => r.id)).toEqual(["bbbbbbbb", "aaaaaaaa"]);
    expect(rowCells(rows[0], now)).toMatchObject({ needs: "", task: "#579 Fix the install link", repo: "o/zeta", phase: "Active", pr: "#580", id: "aaaaaaaa" });
  });
});

describe("statusCell and roomRow", () => {
  it("shows the status words with the raw phase as the tooltip, and the phase chip without a status", () => {
    const td = statusCell({ kind: "running", icon: "●", text: "Running — implementer, 20 s" }, "Implementing");
    expect(td.className).toBe("status");
    expect(td.title).toBe("Implementing");
    expect(td.querySelector(".row-status")?.getAttribute("data-kind")).toBe("running");
    expect(td.querySelector(".row-status-words")?.textContent).toBe("Running — implementer");
    const chip = statusCell(undefined, "Open");
    expect(chip.querySelector("span.chip.chip-phase")?.textContent).toBe("Open");
    expect(chip.title).toBe("");
  });
  it("builds a room's row: the needs pill, the task link, the repository, the status, the PR, the last activity and the id", () => {
    const tr = roomRow(rows[1], now);
    expect(tr.className).toBe("room-row");
    expect([...tr.cells].map((c) => c.className)).toEqual(["", "", "repo", "status", "", "", "room-id"]);
    expect(tr.querySelector(".needs-pill")?.textContent).toBe("question");
    const link = tr.querySelector("a.task-link")!;
    expect([link.textContent, link.getAttribute("href")]).toEqual(["#12 Rooms sorting", "/r/bbbbbbbb"]);
    expect(tr.cells[5].textContent).toBe("—");
    expect(tr.cells[6].textContent).toBe("bbbbbbbb");
  });
});

describe("renderRoomsTable", () => {
  afterEach(() => document.body.replaceChildren());
  const quiet = { now, label: "Rooms", onSort: () => {} };
  const sortButton = (t: HTMLElement, key: string) => t.querySelector<HTMLButtonElement>(`button.sort[data-sort="${key}"]`)!;

  it("builds table.rooms with its label, seven column headers and a button in each sortable one", () => {
    const host = document.createElement("div");
    const t = renderRoomsTable(host, { ...quiet, rows, sort: DEFAULT_SORT });
    expect(host.firstElementChild).toBe(t);
    expect(t.className).toBe("rooms room-list");
    expect(t.getAttribute("aria-label")).toBe("Rooms");
    const ths = [...t.querySelectorAll("thead th")];
    expect(ths.map((th) => th.textContent)).toEqual(["Needs you", "Task", "Repository", "Status", "PR", "Last activity↓", "Room"]);
    expect(ths.every((th) => th.getAttribute("scope") === "col")).toBe(true);
    expect([...t.querySelectorAll<HTMLElement>("th button.sort")].map((b) => b.dataset.sort)).toEqual(["task", "repo", "status", "pr", "last"]);
    expect(t.querySelectorAll("th[aria-sort]")).toHaveLength(1);
    expect(sortButton(t, "last").closest("th")?.getAttribute("aria-sort")).toBe("descending");
    expect(t.querySelector(".sort-arrow")?.getAttribute("aria-hidden")).toBe("true");
  });

  it("renders one row per room, in the order given", () => {
    const t = renderRoomsTable(document.createElement("div"), { ...quiet, rows: [rows[1], rows[0]], sort: { key: "repo", dir: "asc" } });
    const trs = [...t.tBodies[0].rows];
    expect(trs.map((tr) => tr.className)).toEqual(["room-row", "room-row"]);
    expect(trs.map((tr) => tr.querySelector("a.task-link")?.getAttribute("href"))).toEqual(["/r/bbbbbbbb", "/r/aaaaaaaa"]);
    expect(trs.map((tr) => tr.querySelector("td.room-id")?.textContent)).toEqual(["bbbbbbbb", "aaaaaaaa"]);
    expect(trs[0].cells.length).toBe(7);
    expect(sortButton(t, "repo").closest("th")?.getAttribute("aria-sort")).toBe("ascending");
    expect(sortButton(t, "repo").textContent).toBe("Repository↑");
  });

  it("asks for the next order on a header click, and sorts nothing itself", () => {
    const asked: RoomSort[] = [];
    const host = document.createElement("div");
    const opts = { rows, now, label: "Rooms", onSort: (next: RoomSort) => { asked.push(next); } };
    const t = renderRoomsTable(host, { ...opts, sort: DEFAULT_SORT });
    sortButton(t, "last").click();
    sortButton(t, "pr").click();
    expect(asked).toEqual([{ key: "last", dir: "asc" }, { key: "pr", dir: "desc" }]);
    expect(t.querySelector("th[aria-sort]")?.textContent).toBe("Last activity↓");
    expect([...t.tBodies[0].rows].map((tr) => tr.querySelector("td.room-id")?.textContent)).toEqual(["aaaaaaaa", "bbbbbbbb"]);
    renderRoomsTable(host, { ...opts, sort: { key: "pr", dir: "desc" } });
    sortButton(t, "pr").click();
    expect(asked[2]).toEqual({ key: "pr", dir: "asc" });
  });

  it("updates the same table on a second call for the same host, and a header button keeps the focus", () => {
    const host = document.createElement("div");
    document.body.append(host);
    const t = renderRoomsTable(host, { ...quiet, rows, sort: DEFAULT_SORT });
    const button = sortButton(t, "repo");
    button.focus();
    const again = renderRoomsTable(host, { ...quiet, rows: [rows[0]], sort: { key: "repo", dir: "asc" }, label: "Rooms of one repository" });
    expect(again).toBe(t);
    expect(host.querySelectorAll("table")).toHaveLength(1);
    expect(document.activeElement).toBe(button);
    expect(t.tBodies[0].rows.length).toBe(1);
    expect(t.getAttribute("aria-label")).toBe("Rooms of one repository");
    expect(t.querySelectorAll("th[aria-sort]")).toHaveLength(1);
    expect(button.closest("th")?.getAttribute("aria-sort")).toBe("ascending");
  });

  it("focuses the same room's link again after its row is rebuilt", () => {
    const host = document.createElement("div");
    document.body.append(host);
    const t = renderRoomsTable(host, { ...quiet, rows, sort: DEFAULT_SORT });
    const link = t.querySelector<HTMLAnchorElement>('a[href="/r/aaaaaaaa"]')!;
    link.focus();
    renderRoomsTable(host, { ...quiet, rows: [rows[1], rows[0]], sort: DEFAULT_SORT });
    expect(document.activeElement).not.toBe(link);
    expect(document.activeElement?.getAttribute("href")).toBe("/r/aaaaaaaa");
  });

  it("keeps the focus on the same room's project link, not the first link to that project", () => {
    const host = document.createElement("div");
    document.body.append(host);
    const two = ["aaaaaaaa", "bbbbbbbb"].map((id) => ({ ...rows[0], id, project: { id: "k3f7a2qz", title: "Two rooms", number: 7 } }) as unknown as RoomRow);
    const t = renderRoomsTable(host, { ...quiet, rows: two, sort: DEFAULT_SORT });
    const link = (row: number) => [...t.tBodies[0].rows[row].querySelectorAll("a")].find((a) => a.getAttribute("href")!.startsWith("/projects"))!;
    link(1).focus();
    renderRoomsTable(host, { ...quiet, rows: two, sort: DEFAULT_SORT });
    expect(document.activeElement).toBe(link(1));
  });

  it("puts its table back in a host that was emptied", () => {
    const host = document.createElement("div");
    const t = renderRoomsTable(host, { ...quiet, rows, sort: DEFAULT_SORT });
    host.replaceChildren();
    expect(renderRoomsTable(host, { ...quiet, rows: [], sort: DEFAULT_SORT })).toBe(t);
    expect(host.firstElementChild).toBe(t);
    expect(t.tBodies[0].rows.length).toBe(0);
  });

  it("is the table the Rooms list renders: view.ts builds none of its own", () => {
    const src = readFileSync(join(__dirname, "../src/view.ts"), "utf8");
    expect(src).toMatch(/renderRoomsTable\(main, /);
    expect(src).not.toMatch(/createElement\("(table|thead|tbody)"\)/);
  });
});
