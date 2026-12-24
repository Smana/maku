import { describe, expect, it, vi } from "vitest";
import type { RoomEvent } from "../src/conn";
import { mountEarlier } from "../src/earlier";
import { mountViews } from "../src/roomview";

const event = (seq: number): RoomEvent => ({ v: 1, id: String(seq), seq, roomId: "3kq7x2ma", actor: { kind: "human", id: "human:a" },
  type: "message", origin: "broker", ts: "2026-10-06T10:00:00Z", redactions: [], payload: { kind: "chat", text: `say ${seq}`, delivery: "none" } });
const log = (n: number) => vi.fn(async (after: number, limit: number) =>
  Array.from({ length: Math.min(limit, Math.max(0, n - after)) }, (_, i) => event(after + 1 + i)));
const press = (e: HTMLElement) => e.querySelector<HTMLButtonElement>("button[data-act=load-earlier]")!.click();
const line = (e: HTMLElement) => e.querySelector<HTMLElement>(".earlier-line")!;
const seqs = (e: HTMLElement) => [...e.querySelectorAll<HTMLElement>(".view-chat [data-seq]")].map((r) => Number(r.dataset.seq));

describe("the events before the page's log", () => {
  it("says how many are not shown, loads them all in order above, then says nothing", async () => {
    const load = log(918);
    const before = vi.fn();
    const e = mountEarlier({ load, views: (el) => mountViews(el), before });
    expect(line(e.el).hidden).toBe(true); // nothing known yet
    e.starts(419);
    e.starts(700); // a reconnect's first event is not the log's start
    expect(line(e.el).hidden).toBe(false);
    expect(line(e.el).textContent).toContain("418 earlier events not shown");
    press(e.el);
    expect(before).toHaveBeenCalledOnce();
    await vi.waitFor(() => expect(line(e.el).hidden).toBe(true));
    expect(seqs(e.el)).toEqual(Array.from({ length: 418 }, (_, i) => i + 1));
    expect(e.el.querySelector("section")!.getAttribute("aria-label")).toBe("Events 1 to 418");
  });
  it("says nothing for a log that starts at its first event", () => {
    const e = mountEarlier({ load: log(5), views: (el) => mountViews(el) });
    e.starts(1);
    expect(line(e.el).hidden).toBe(true);
  });
  it("loads a very long log a block at a time, each above the last", async () => {
    const e = mountEarlier({ load: log(30), views: (el) => mountViews(el), max: 10 });
    e.starts(16);
    press(e.el);
    await vi.waitFor(() => expect(line(e.el).textContent).toMatch(/^5 earlier events not shown/));
    press(e.el);
    await vi.waitFor(() => expect(line(e.el).hidden).toBe(true));
    expect(seqs(e.el)).toEqual(Array.from({ length: 15 }, (_, i) => i + 1));
  });
  it("says why a load failed, draws nothing, and can be pressed again", async () => {
    const load = vi.fn(async (): Promise<RoomEvent[]> => { throw new Error("The room's log is unavailable: 503"); });
    const e = mountEarlier({ load, views: (el) => mountViews(el) });
    e.starts(3);
    press(e.el);
    await vi.waitFor(() => expect(line(e.el).textContent).toContain("Not loaded: The room's log is unavailable: 503"));
    expect(e.el.querySelector("section")).toBeNull();
    expect(e.el.querySelector("button")!.disabled).toBe(false);
    expect(line(e.el).textContent).toContain("2 earlier events not shown");
  });
});
