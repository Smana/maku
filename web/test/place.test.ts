// SPDX-License-Identifier: Apache-2.0
// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { mountPlace } from "../src/place";

// A column of rows 100 px tall, scrolled by y: jsdom lays nothing out.
let y = 0;
Object.defineProperty(window, "scrollY", { configurable: true, get: () => y });
const column = (seqs: number[], shown = true) => {
  const root = document.createElement("div");
  seqs.forEach((s, n) => {
    const row = root.appendChild(document.createElement("div"));
    row.dataset.seq = String(s);
    row.getBoundingClientRect = () => ({ top: n * 100 - y, bottom: n * 100 + 100 - y, height: shown ? 100 : 0 }) as DOMRect;
  });
  document.body.replaceChildren(root);
  return root;
};
const by = vi.fn((d: number) => { y += d; });
const mount = (root: HTMLElement, again: boolean, o: { log?: boolean; tail?: boolean; link?: boolean; openLog?: () => void } = {}) =>
  mountPlace("3kq7x2ma", { root: () => root, top: () => 0, log: () => o.log ?? true, atTail: () => o.tail ?? false,
    openLog: o.openLog ?? (() => {}), again: () => again, linked: () => o.link ?? false, scrollBy: by });
const saveAt = (at: number, o = {}) => { y = at; const p = mount(column([1, 2, 3, 4]), false, o); dispatchEvent(new Event("pagehide")); p.dispose(); y = 0; };

describe("the last row read", () => {
  beforeEach(() => { vi.useFakeTimers(); y = 0; by.mockClear(); sessionStorage.clear(); });
  afterEach(() => vi.useRealTimers());

  it("comes back on a reload, to the pixel, once its row is there", () => {
    saveAt(230); // row 3, 30 px into it
    const root = column([1, 2]);
    const p = mount(root, true);
    p.ready();
    vi.advanceTimersByTime(300);
    expect(by).not.toHaveBeenCalled();
    root.append(...column([1, 2, 3, 4]).children);
    document.body.replaceChildren(root);
    vi.advanceTimersByTime(300);
    expect(by).toHaveBeenCalledTimes(1);
    expect(y).toBe(230);
    vi.advanceTimersByTime(5000);
    expect(by).toHaveBeenCalledTimes(1);
    p.dispose();
  });
  it("corrects itself while the page above the row still changes height, then lets go", () => {
    saveAt(230);
    mount(column([1, 2, 3, 4]), true).ready();
    expect(y).toBe(230);
    y = 196; // the header shrank by 34 px
    vi.advanceTimersByTime(100);
    expect(y).toBe(230);
    vi.advanceTimersByTime(500);
    y = 100;
    vi.advanceTimersByTime(5000);
    expect(y).toBe(100);
  });
  it("opens the log it was read in", () => {
    saveAt(230);
    const openLog = vi.fn();
    mount(column([1, 2, 3, 4]), true, { openLog }).ready();
    expect(openLog).toHaveBeenCalledTimes(1);
  });
  it.each<[string, () => void, boolean, object]>([
    ["the page is opened afresh", () => saveAt(230), false, {}],
    ["the URL names something to land on", () => saveAt(230), true, { link: true }],
    ["the reader was at the tail", () => saveAt(230, { tail: true }), true, {}],
    ["the reader was at the top", () => saveAt(0), true, {}],
    ["the log was folded", () => saveAt(230, { log: false }), true, {}],
  ])("does nothing when %s", (_, save, again, o) => {
    save();
    const openLog = vi.fn();
    mount(column([1, 2, 3, 4]), again, { ...o, openLog }).ready();
    vi.advanceTimersByTime(5000);
    expect(by).not.toHaveBeenCalled();
    expect(openLog).not.toHaveBeenCalled();
  });
  it("gives up when the reader scrolls first, or the row never comes", () => {
    saveAt(230);
    const p = mount(column([1, 2]), true);
    p.ready();
    dispatchEvent(new Event("wheel"));
    column([1, 2, 3, 4]);
    vi.advanceTimersByTime(6000);
    expect(by).not.toHaveBeenCalled();
    p.dispose();
  });
});
