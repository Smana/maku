// SPDX-License-Identifier: Apache-2.0

import { afterEach, describe, expect, it } from "vitest";
import { groupOf, moveRoom, PAGE, renderRoomList, roomAct, roomItem } from "../src/rooms-list";
import type { RoomRow } from "../src/rooms-table";

const now = new Date("2026-12-24T12:00:00Z");
const row = (o: Partial<RoomRow> = {}): RoomRow => ({ id: "aaaaaaaa", phase: "Active", owner: "", driver: "", dataClass: "internal", lastSeq: 1, ...o });
const status = (kind: string) => ({ kind, icon: "?", text: kind });
const need = (kind: string, o: Partial<NonNullable<RoomRow["need"]>> = {}) => ({ needsYou: 1, need: { kind, id: "x1", what: "", ...o } });
afterEach(() => document.body.replaceChildren());

describe("groupOf", () => {
  it.each([
    ["running", "running"], ["queued", "running"],
    ["waiting-you", "needs"], ["waiting-other", "waiting"], ["waiting-pr", "waiting"], ["waiting", "waiting"],
    ["finished", "finished"], ["done", "finished"], ["failed", "finished"], ["stopped", "finished"],
    ["a-kind-from-a-newer-broker", "waiting"], ["", "waiting"],
  ])("puts %s under %s", (kind, group) => expect(groupOf(row({ status: status(kind) }))).toBe(group));
  it("puts what needs you first whatever its status, and a row without one under Waiting", () => {
    expect(groupOf(row({ status: status("failed"), needsYou: 1 }))).toBe("needs");
    expect(groupOf(row())).toBe("waiting");
  });
});

describe("roomAct", () => {
  it.each([
    ["question", {}, "Answer", "needs-title"],
    ["mention", {}, "Reply", "team"],
    ["plan_review", {}, "Review", "needs-title"],
    ["merge", {}, "Review", "needs-title"],
    ["approval", {}, "Review", "approval-x1"],
    ["capability_approval", {}, "Review", "capability-x1"],
    ["recovery", {}, "Retry", "needs-title"],
    ["recovery", { retryHeld: true }, "Review", "needs-title"],
    ["recovery", { waitsFor: { issue: 12, why: "dropped" } }, "Decide", "needs-title"],
    ["failed_check", {}, "Retry", "needs-title"],
    ["something_new", {}, "Review", "needs-title"],
  ])("%s %o reads %s and opens #%s", (kind, o, label, card) =>
    expect(roomAct(row(need(kind, o)))).toEqual({ label, href: `/r/aaaaaaaa#${card}` }));
  it("names none for a room that does not need you", () => expect(roomAct(row({ status: status("running") }))).toBeUndefined());
});

describe("roomItem", () => {
  it("is the title, then the status, repository, pull request and age", () => {
    const li = roomItem(row({ issue: 949, title: "Fix it", repository: "o/r", pr: 7, prURL: "https://github.com/o/r/pull/7", lastEventAt: "2026-12-24T11:00:00Z", status: status("running") }), now);
    const title = li.querySelector<HTMLAnchorElement>(".task-link")!;
    expect([title.textContent, title.getAttribute("href"), title.title]).toEqual(["#949 Fix it", "/r/aaaaaaaa", "Room aaaaaaaa"]);
    expect([...li.querySelector(".room-meta")!.children].map((c) => c.textContent!.trim())).toEqual(["running", "o/r", "PR #7 ↗", "1 h ago"]);
    expect(li.querySelector('a[href="https://github.com/o/r/pull/7"]')?.getAttribute("aria-label")).toBe("PR #7 (opens in a new tab)");
  });
  it("only ever links: an act is no button", () => {
    const li = roomItem(row(need("recovery")), now);
    expect(li.querySelector("button")).toBeNull();
    expect(li.querySelector("a.room-act")?.getAttribute("aria-label")).toBe("Retry: Room aaaaaaaa");
  });
});

describe("renderRoomList", () => {
  const many = (n: number, o: Partial<RoomRow> = {}) => Array.from({ length: n }, (_, i) => row({ id: `r${String(i).padStart(7, "0")}`, status: status("done"), ...o }));
  const mount = (rows: RoomRow[], o = {}) => {
    const host = document.createElement("div");
    document.body.append(host);
    const draw = (rs = rows) => renderRoomList(host, { rows: rs, now, empty: "None", ...o });
    draw();
    return { host, draw };
  };
  const heads = (host: HTMLElement) => [...host.querySelectorAll("h2")].map((h) => h.textContent);
  it("shows the groups in one order, hides an empty one and keeps the given order inside each", () => {
    const { host } = mount([row({ id: "dddddddd", status: status("done") }), row({ id: "bbbbbbbb", status: status("running") }), row({ id: "cccccccc", needsYou: 1 }), row({ id: "aaaaaaaa", status: status("queued") })]);
    expect(heads(host)).toEqual(["Needs you 1", "Running 2", "Finished 1"]);
    expect([...host.querySelectorAll<HTMLElement>(".room-row")].map((r) => r.dataset.keep)).toEqual(["cccccccc", "bbbbbbbb", "aaaaaaaa", "dddddddd"]);
    for (const s of host.querySelectorAll("section")) expect(host.querySelector(`#${s.getAttribute("aria-labelledby")}`)).not.toBeNull();
  });
  it("puts closed rooms under one heading, and says why it is empty", () => {
    expect(heads(mount(many(2), { closed: true }).host)).toEqual(["Closed in the last 30 days 2"]);
    expect(mount([]).host.textContent).toBe("None");
  });
  it("shows 50 rows of a group, then 50 more, and stays open through a refresh", () => {
    const { host, draw } = mount(many(120));
    const count = () => host.querySelectorAll(".room-row").length;
    const more = () => host.querySelector<HTMLButtonElement>(".rooms-more");
    expect([count(), more()?.textContent]).toEqual([PAGE, "Show 50 more"]);
    more()!.click();
    expect([count(), more()?.textContent]).toEqual([100, "Show 20 more"]);
    expect((document.activeElement as HTMLElement).title).toBe("Room r0000050");
    draw();
    expect(count()).toBe(100);
    more()!.click();
    expect([count(), more()]).toEqual([120, null]);
  });
  it("keeps the focus on the same room when the list is drawn again", () => {
    const { host, draw } = mount(many(3));
    host.querySelectorAll<HTMLElement>(".task-link")[2].focus();
    draw([many(3)[2], ...many(2)]);
    expect((document.activeElement as HTMLElement).title).toBe("Room r0000002");
  });
  it("moves by one row and stops at either end", () => {
    const { host } = mount(many(2));
    const at = () => (document.activeElement as HTMLElement).title;
    moveRoom(host, -1); expect(at()).toBe("Room r0000000");
    moveRoom(host, 1); moveRoom(host, 1); expect(at()).toBe("Room r0000001");
    expect(() => moveRoom(document.createElement("div"), 1)).not.toThrow();
  });
});
