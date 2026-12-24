// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it, vi } from "vitest";
import type { NeedsPage } from "../src/api";
import { answersNeed, mountNextRoom } from "../src/nextroom";

const need = (room: string, o = {}) => ({ kind: "merge", id: "n1", what: "", room, ...o });
const page = (...items: object[]) => ({ apiVersion: "needs/v1", items }) as NeedsPage;
const link = (e: HTMLElement) => e.querySelector("a");

describe("mountNextRoom", () => {
  it("says nothing and asks nothing before an act", () => {
    const needs = vi.fn();
    const n = mountNextRoom("aaaaaaaa", needs);
    expect([n.el.hidden, needs.mock.calls.length]).toEqual([true, 0]);
  });
  it.each([
    ["the first other room, by its issue", [need("aaaaaaaa"), need("bbbbbbbb", { issue: 949 }), need("cccccccc")], "Next waiting room: #949", "/r/bbbbbbbb#needs-title"],
    ["a room without an issue, by its id, at its approval", [need("bbbbbbbb", { kind: "approval", id: "ap1" })], "Next waiting room: bbbbbbbb", "/r/bbbbbbbb#approval-ap1"],
  ])("links %s", async (_, items, text, href) => {
    const read = vi.fn();
    const n = mountNextRoom("aaaaaaaa", async () => page(...items), read);
    await n.acted();
    expect([n.el.hidden, link(n.el)?.textContent?.trim(), link(n.el)?.getAttribute("href")]).toEqual([false, text, href]);
    expect(read).toHaveBeenCalledWith(items.length);
  });
  it("goes when no other room waits any more, or the list cannot be read", async () => {
    const answers = [async () => page(need("bbbbbbbb")), async () => page(need("aaaaaaaa")), async () => page(need("bbbbbbbb")), async () => { throw new Error("503"); }];
    const n = mountNextRoom("aaaaaaaa", () => answers.shift()!());
    const seen: boolean[] = [];
    for (let i = 0; i < 4; i++) { await n.acted(); seen.push(n.el.hidden); }
    expect(seen).toEqual([false, true, false, true]);
  });
  it("keeps the answer to the last act when two overlap", async () => {
    let first!: (p: NeedsPage) => void;
    const answers = [new Promise<NeedsPage>((r) => { first = r; }), Promise.resolve(page())];
    const n = mountNextRoom("aaaaaaaa", () => answers.shift()!);
    const slow = n.acted();
    await n.acted();
    first(page(need("bbbbbbbb")));
    await slow;
    expect(n.el.hidden).toBe(true);
  });
  it.each([["decide", true], ["answer", true], ["plan", true], ["retry", true], ["split", true], ["message", false], ["stop", false], ["start_run", false], ["", false]])(
    "an act %s answers a need: %s", (kind, want) => expect(answersNeed(kind)).toBe(want));
});
