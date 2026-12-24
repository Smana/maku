// SPDX-License-Identifier: Apache-2.0

import { afterEach, describe, expect, it } from "vitest";
import { rowsAfter } from "../src/chat";
import { mountFollow, type Scroller } from "../src/follow";

// A page that scrolls as a test says: y is the scroll offset, gap the distance left to the bottom.
// toBottom records how it was asked to go there; scroll() is the reader moving.
function fakeScroller() {
  let listener: (() => void) | undefined;
  const s: { y: number; gap: number; moves: boolean[]; scroller: Scroller; scroll(y: number, gap: number): void } = {
    y: 0, gap: 0, moves: [] as boolean[],
    scroller: {
      y: () => s.y, gap: () => s.gap,
      toBottom: (smooth: boolean) => { s.moves.push(smooth); s.y += s.gap; s.gap = 0; listener?.(); },
      listen: (cb: () => void) => { listener = cb; return () => { listener = undefined; }; },
    } satisfies Scroller,
    scroll(y: number, gap: number) { s.y = y; s.gap = gap; listener?.(); },
  };
  return s;
}

function page(reduce = false) {
  const chat = document.createElement("div");
  const s = fakeScroller();
  const f = mountFollow(chat, { scroller: s.scroller, reduce: () => reduce, frame: (cb) => cb() });
  document.body.append(chat, f.button, f.chip);
  let seq = 0;
  const row = (hidden = false) => {
    const r = document.createElement("div");
    r.dataset.seq = String(++seq);
    r.hidden = hidden;
    chat.append(r);
    f.changed();
  };
  const chip = () => (f.chip.hidden ? "" : f.chip.textContent);
  return { chat, s, f, row, chip, pressed: () => f.button.getAttribute("aria-pressed") };
}

afterEach(() => document.body.replaceChildren());

describe("rowsAfter", () => {
  const chat = (html: string) => { const d = document.createElement("div"); d.innerHTML = html; return d; };
  it.each([
    ["rows past the seq", chat(`<div data-seq="1"></div><div data-seq="2"></div><div data-seq="3"></div>`), 1, 2],
    ["a row's own parts count once", chat(`<div data-seq="2"><div data-seq="3"></div></div>`), 1, 1],
    ["a hidden row does not count", chat(`<div data-seq="2" hidden></div><div data-seq="3"></div>`), 1, 1],
    ["a row in a folded step does not count", chat(`<details><summary>s</summary><div data-seq="2"></div></details>`), 1, 0],
    ["nothing past it", chat(`<div data-seq="1"></div>`), 1, 0],
  ])("%s", (_, c, after, want) => expect(rowsAfter(c, after)).toBe(want));
});

describe("Follow", () => {
  it("says what it does, not that it follows the room", () => {
    const f = mountFollow(document.createElement("div"), { scroller: { y: () => 0, gap: () => 0, toBottom: () => {}, listen: () => () => {} } });
    expect(f.button.querySelector("span")!.textContent).toBe("Stick to latest");
    f.dispose();
  });

  it("is a toggle button with its key, on while a run is on and off when none is", () => {
    const p = page();
    expect(p.f.button.tagName).toBe("BUTTON");
    expect(p.f.button.getAttribute("aria-keyshortcuts")).toBe("f");
    p.f.running(true);
    expect(p.pressed()).toBe("true");
    p.f.running(false);
    expect(p.pressed()).toBe("false");
  });

  it("keeps the view at the bottom as rows arrive, without a smooth scroll", () => {
    const p = page();
    p.f.running(true);
    p.s.gap = 300;
    p.row();
    expect(p.s.gap).toBe(0);
    expect(p.s.moves.at(-1)).toBe(false);
    expect(p.chip()).toBe("");
  });

  it("turns itself off when the reader scrolls up, and counts what arrives below", () => {
    const p = page();
    p.f.running(true);
    p.row();
    p.s.scroll(1000, 0);
    p.s.scroll(600, 400); // up
    expect(p.pressed()).toBe("false");
    expect(p.chip()).toBe("");
    p.row();
    p.row(true); // hidden: not shown, not counted
    p.row();
    expect(p.s.y).toBe(600); // left where the reader is
    expect(p.chip()).toContain("2 new below");
  });

  it("ignores a scroll that only ends near the bottom, as a row leaving the top does", () => {
    const p = page();
    p.f.running(true);
    p.s.scroll(1000, 0);
    p.s.scroll(980, 20);
    expect(p.pressed()).toBe("true");
  });

  it.each([
    ["smoothly", false, true],
    ["at once under reduced motion", true, false],
  ])("jumps down from its chip %s and turns Follow back on", (_, reduce, smooth) => {
    const p = page(reduce);
    p.f.running(true);
    p.s.scroll(1000, 0);
    p.s.scroll(200, 800);
    p.row();
    p.f.chip.querySelector("button")!.click();
    expect(p.s.moves.at(-1)).toBe(smooth);
    expect(p.pressed()).toBe("true");
    expect(p.chip()).toBe("");
  });

  it("stays on when the page's own height moves the view up, as a status band that grows does", () => {
    const p = page();
    p.f.running(true);
    p.s.y = 100;
    p.row();
    // The page got shorter, then longer, before the scroll event came: the view is higher, and not by the reader.
    p.s.scroll(60, 140);
    expect(p.pressed()).toBe("true");
    expect(p.s.gap).toBe(0); // back at the bottom
    // The same height and a view further up: that is the reader.
    p.s.scroll(p.s.y - 90, 90);
    expect(p.pressed()).toBe("false");
  });

  it("turns back on when the reader scrolls back to the bottom, unless the reader turned it off", () => {
    const p = page();
    p.f.running(true);
    p.s.scroll(1000, 0);
    p.s.scroll(200, 800);
    p.row();
    p.s.scroll(1100, 0);
    expect(p.pressed()).toBe("true");
    expect(p.chip()).toBe("");
    p.f.toggle(); // off, by the reader
    p.s.scroll(1000, 100);
    p.s.scroll(1100, 0);
    expect(p.pressed()).toBe("false");
  });

  it("toggles by hand: on goes to the bottom, off stays", () => {
    const p = page();
    p.f.running(false);
    p.s.scroll(100, 900);
    p.f.button.click();
    expect(p.pressed()).toBe("true");
    expect(p.s.gap).toBe(0);
    p.f.button.click();
    expect(p.pressed()).toBe("false");
  });

  it("follows the run: a run that starts turns it on again", () => {
    const p = page();
    p.f.running(true);
    p.f.toggle();
    expect(p.pressed()).toBe("false");
    p.f.running(true); // no change: the reader's choice stands
    expect(p.pressed()).toBe("false");
    p.f.running(false);
    p.f.running(true);
    expect(p.pressed()).toBe("true");
  });

  it("lets go when the page takes the reader somewhere, until the reader turns it on", () => {
    const p = page();
    p.f.running(true);
    p.f.hold();
    expect(p.pressed()).toBe("false");
    p.s.scroll(1000, 0);
    expect(p.pressed()).toBe("false");
  });

  it("scrolls once per frame however many rows arrive in it", () => {
    const chat = document.createElement("div");
    const s = fakeScroller();
    const frames: (() => void)[] = [];
    const f = mountFollow(chat, { scroller: s.scroller, frame: (cb) => frames.push(cb) });
    f.running(true);
    const before = s.moves.length;
    for (let i = 0; i < 50; i++) f.changed();
    expect(frames).toHaveLength(1);
    frames[0]();
    expect(s.moves.length - before).toBe(1);
  });

  // The history a page loads is not news: an idle room (Follow off) replays its log under the first
  // state frame, and none of it counts. A reconnect's frame moves nothing: the reader's rows stay
  // what they were, and what the reader missed while away is new below.
  it("never counts the history the page loaded, nor what a reconnect's frame covers, as new", () => {
    const p = page();
    p.f.running(false);
    p.f.loaded(3);
    p.row(); p.row(); p.row();
    expect(p.chip()).toBe("");
    p.row();
    expect(p.chip()).toBe("1 new below");
    p.f.loaded(6); // a reconnect: only the first frame's history is the page's own
    p.row(); p.row();
    expect(p.chip()).toBe("3 new below");
  });
  it("stops listening when disposed", () => {
    const p = page();
    p.f.running(true);
    p.f.dispose();
    p.s.scroll(1000, 0);
    p.s.scroll(100, 900);
    expect(p.pressed()).toBe("true");
  });
});
