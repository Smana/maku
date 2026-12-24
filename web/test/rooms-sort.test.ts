// SPDX-License-Identifier: Apache-2.0

import { afterEach, describe, expect, it, vi } from "vitest";
import {
  DEFAULT_SORT, matchesQuery, readSort, SORT_STORAGE_KEY, sortRooms, SORTS, storeSort, type RoomRow,
} from "../src/rooms-table";
import { listRooms, searchDebounce } from "../src/view";

const base = { owner: "", driver: "", dataClass: "internal", lastSeq: 1, phase: "Active" };
const at = (h: number) => `2026-11-26T${String(h).padStart(2, "0")}:00:00Z`;
const st = (kind: string) => ({ kind, icon: "", text: kind });
const rows: RoomRow[] = [
  { ...base, id: "aaaaaaaa", repository: "o/zeta", issue: 579, pr: 580, title: "Fix the install link", lastEventAt: at(9), status: st("running") },
  { ...base, id: "bbbbbbbb", repository: "o/alpha", issue: 12, title: "Rooms sorting", lastEventAt: at(11), status: st("done") },
  { ...base, id: "cccccccc", repository: "O/Beta", issue: 300, pr: 9, title: "Escalated thing", lastEventAt: at(8), status: st("waiting"), needsYou: 1,
    need: { kind: "question", id: "n", what: "q" } },
  { ...base, id: "dddddddd", repository: "o/alpha", lastEventAt: at(10), status: st("failed") },
];
const ids = (r: RoomRow[]) => r.map((x) => x.id);

describe("sortRooms", () => {
  it("pins the rooms that need you on top in the default sort, then newest activity", () => {
    expect(ids(sortRooms(rows, DEFAULT_SORT))).toEqual(["cccccccc", "bbbbbbbb", "dddddddd", "aaaaaaaa"]);
  });
  it("drops the pin on any other column, and on last activity reversed", () => {
    expect(ids(sortRooms(rows, { key: "last", dir: "asc" }))).toEqual(["cccccccc", "aaaaaaaa", "dddddddd", "bbbbbbbb"]);
    expect(ids(sortRooms(rows, { key: "repo", dir: "asc" }))).toEqual(["bbbbbbbb", "dddddddd", "cccccccc", "aaaaaaaa"]);
    expect(ids(sortRooms(rows, { key: "repo", dir: "desc" }))).toEqual(["aaaaaaaa", "cccccccc", "bbbbbbbb", "dddddddd"]);
  });
  it("orders a status most severe first: failed, escalated and needs-human together, ended last", () => {
    expect(ids(sortRooms(rows, { key: "status", dir: "asc" }))).toEqual(["dddddddd", "cccccccc", "aaaaaaaa", "bbbbbbbb"]);
    expect(ids(sortRooms(rows, { key: "status", dir: "desc" }))).toEqual(["bbbbbbbb", "aaaaaaaa", "cccccccc", "dddddddd"]);
    const unknown = { ...rows[0], id: "eeeeeeee", status: undefined };
    expect(sortRooms([unknown, rows[1]], { key: "status", dir: "asc" })[1].id).toBe("eeeeeeee");
  });
  it("sorts PR and Task by number, rooms without one last whichever way", () => {
    expect(ids(sortRooms(rows, { key: "pr", dir: "desc" }))).toEqual(["aaaaaaaa", "cccccccc", "bbbbbbbb", "dddddddd"]);
    expect(ids(sortRooms(rows, { key: "pr", dir: "asc" }))).toEqual(["cccccccc", "aaaaaaaa", "bbbbbbbb", "dddddddd"]);
    expect(ids(sortRooms(rows, { key: "task", dir: "desc" }))).toEqual(["aaaaaaaa", "cccccccc", "bbbbbbbb", "dddddddd"]);
    expect(ids(sortRooms(rows, { key: "task", dir: "asc" }))).toEqual(["bbbbbbbb", "cccccccc", "aaaaaaaa", "dddddddd"]);
  });
  it("breaks ties on fields a refresh does not change, so an order holds whatever the input order", () => {
    const same = rows.map((r) => ({ ...r, repository: "o/same" }));
    const one = ids(sortRooms(same, { key: "repo", dir: "asc" }));
    expect(ids(sortRooms([...same].reverse(), { key: "repo", dir: "asc" }))).toEqual(one);
    // newer activity on a row does not move it within its repository
    const touched = same.map((r) => (r.id === "dddddddd" ? { ...r, lastEventAt: at(12) } : r));
    expect(ids(sortRooms(touched, { key: "repo", dir: "asc" }))).toEqual(one);
  });
});

describe("the stored sort", () => {
  afterEach(() => localStorage.clear());
  it("round-trips, and falls back to the default on junk or a storage that throws", () => {
    for (const { sort } of SORTS) {
      storeSort(sort, localStorage);
      expect(readSort(localStorage)).toEqual(sort);
    }
    // An order an older page kept and this one no longer offers.
    storeSort({ key: "repo", dir: "desc" }, localStorage);
    expect(readSort(localStorage)).toEqual(DEFAULT_SORT);
    localStorage.setItem(SORT_STORAGE_KEY, "{not json");
    expect(readSort(localStorage)).toEqual(DEFAULT_SORT);
    localStorage.setItem(SORT_STORAGE_KEY, JSON.stringify({ key: "room", dir: "asc" }));
    expect(readSort(localStorage)).toEqual(DEFAULT_SORT);
    const broken = { getItem: () => { throw new Error("denied"); }, setItem: () => { throw new Error("denied"); } } as unknown as Storage;
    expect(readSort(broken)).toEqual(DEFAULT_SORT);
    expect(() => storeSort({ key: "pr", dir: "asc" }, broken)).not.toThrow();
  });
});

describe("matchesQuery", () => {
  it("matches an issue or PR number, with or without #, and text in title, repository, room id and author", () => {
    const r = { ...rows[0], author: "alice-dev" };
    for (const q of ["#579", "579", " 580 ", "install", "INSTALL LINK", "o/zeta", "aaaa", "alice", "@alice", "@ALICE-DEV", ""]) expect(matchesQuery(r, q), q).toBe(true);
    for (const q of ["#57", "581", "beta", "zzz", "@bob", "@"]) expect(matchesQuery(r, q), q).toBe(false);
  });
});

describe("the room list's sort, search and New room", () => {
  const manualClock = { now: () => 0, set: () => 0, clear: () => {} };
  const mount = async (answers: RoomRow[][], filters = {}) => {
    let n = 0;
    const get = vi.fn(async () => new Response(JSON.stringify(answers[Math.min(n++, answers.length - 1)])));
    const root = document.createElement("div");
    document.body.append(root);
    await listRooms(root, get as unknown as typeof fetch, filters, undefined, { clock: manualClock, store: localStorage });
    return root;
  };
  const shown = (root: HTMLElement) => [...root.querySelectorAll<HTMLElement>(".task-link")].map((a) => a.title.replace("Room ", ""));
  afterEach(() => { document.body.replaceChildren(); localStorage.clear(); vi.useRealTimers(); history.replaceState(null, "", "/"); });

  it("sorts inside each group by the order chosen under Options, and keeps it in this browser", async () => {
    const root = await mount([rows.map((r) => ({ ...r, needsYou: 0, status: st("running") }))]);
    const sort = root.querySelector<HTMLSelectElement>('.more-items select[name="sort"]')!;
    expect(sort.selectedOptions[0].textContent).toBe("Latest activity");
    expect(shown(root)).toEqual(["bbbbbbbb", "dddddddd", "aaaaaaaa", "cccccccc"]);
    sort.value = [...sort.options].find((o) => o.textContent === "Repository, A to Z")!.value;
    sort.dispatchEvent(new Event("change"));
    expect(shown(root)).toEqual(["bbbbbbbb", "dddddddd", "cccccccc", "aaaaaaaa"]);
    expect(JSON.parse(localStorage.getItem(SORT_STORAGE_KEY)!)).toEqual({ key: "repo", dir: "asc" });
  });
  it("opens on the order this browser chose last, the groups before it", async () => {
    storeSort({ key: "status", dir: "asc" }, localStorage);
    const root = await mount([rows]);
    // Needs you, then Running, then Finished: failed before done.
    expect(shown(root)).toEqual(["cccccccc", "aaaaaaaa", "dddddddd", "bbbbbbbb"]);
  });
  it("filters the loaded rows after a pause in typing, says what matched nothing, and clears on Escape", async () => {
    vi.useFakeTimers();
    const root = await mount([rows]);
    const search = root.querySelector('input[name="q"]') as HTMLInputElement;
    expect(search.getAttribute("aria-label")).toBe("Search rooms");
    search.value = "#579";
    search.dispatchEvent(new Event("input"));
    expect(shown(root)).toHaveLength(4); // debounced
    vi.advanceTimersByTime(searchDebounce);
    expect(shown(root)).toEqual(["aaaaaaaa"]);
    search.value = "nothing here";
    search.dispatchEvent(new Event("input"));
    vi.advanceTimersByTime(searchDebounce);
    expect(root.querySelector(".rooms-empty")?.textContent).toBe('No rooms match "nothing here"');
    search.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
    expect(search.value).toBe("");
    expect(shown(root)).toHaveLength(4);
  });
  it("searches the closed view's rows too", async () => {
    vi.useFakeTimers();
    const root = await mount([rows], { closed: true });
    const search = root.querySelector('input[name="q"]') as HTMLInputElement;
    search.value = "alpha";
    search.dispatchEvent(new Event("input"));
    vi.advanceTimersByTime(searchDebounce);
    expect(shown(root)).toEqual(["bbbbbbbb", "dddddddd"]);
  });
  it("opens New room from Options, and explains it in the form", async () => {
    const root = await mount([rows]);
    const more = root.querySelector('button[data-act="more"]') as HTMLButtonElement;
    const panel = root.querySelector(".more-items") as HTMLElement;
    const form = root.querySelector("form.new-room") as HTMLFormElement;
    expect([more.textContent, more.getAttribute("aria-label")]).toEqual(["Options", "Options: sort, filters, refresh and New room"]);
    more.click();
    expect([panel.hidden, more.getAttribute("aria-expanded")]).toEqual([false, "true"]);
    panel.querySelector<HTMLButtonElement>('[data-act="new-room"]')!.click();
    expect([panel.hidden, form.hidden]).toEqual([true, false]);
    expect(form.contains(document.activeElement)).toBe(true);
    expect(form.querySelector(".new-room-lead")?.textContent).toMatch(/drive live in the sandbox, tied to no issue.*cluster tools before filing a task/);
  });
});

describe("the list's keys", () => {
  afterEach(() => { document.body.replaceChildren(); history.replaceState(null, "", "/"); });
  it("j and k move from room to room across the groups, and type as letters in a field", async () => {
    const root = document.createElement("div");
    document.body.append(root);
    await listRooms(root, (async () => new Response(JSON.stringify(rows))) as unknown as typeof fetch, {}, undefined, { clock: { now: () => 0, set: () => 0, clear: () => {} } });
    const press = (key: string, on: EventTarget = document.activeElement ?? document.body) => {
      const e = new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true });
      on.dispatchEvent(e);
      return e.defaultPrevented;
    };
    const at = () => (document.activeElement as HTMLElement).title;
    press("j"); expect(at()).toBe("Room cccccccc");
    press("j"); expect(at()).toBe("Room aaaaaaaa"); // the next group
    root.querySelector<HTMLElement>(".room-act")!.focus();
    press("j"); expect(at()).toBe("Room aaaaaaaa"); // from any control of a row
    press("k"); press("k"); expect(at()).toBe("Room cccccccc");
    expect(press("Enter")).toBe(false); // the link's own: it opens the room
    const search = root.querySelector<HTMLInputElement>('input[name="q"]')!;
    search.focus();
    expect(press("j")).toBe(false);
    expect(document.activeElement).toBe(search);
  });
});
