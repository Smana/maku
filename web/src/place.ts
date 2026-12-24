// SPDX-License-Identifier: Apache-2.0

// Where the reader was in a room's log: a reload, or Back from another page, puts them on the same
// row. Kept in this tab only (sessionStorage), by row and not by pixel: the log is longer by then.
// A room opened afresh, or by a link that names a place in it, starts where ended.ts says.

import { pinnedTop } from "./pinned";

export interface Place {
  ready(): void; // the view is chosen: a kept row may be looked for
  dispose(): void;
}

const TRY_MS = 100;
const SETTLE = 5; // looks after the row is found: the header above it may still change height
const GIVE_UP_MS = 5000; // the history and a run's own log come in pages

interface Kept { seq: number; into: number }

const key = (room: string) => `maku.place.${room}`;

// reloaded is whether the browser came back to this page rather than opened it.
export function reloaded(): boolean {
  const nav = performance.getEntriesByType?.("navigation")[0] as PerformanceNavigationTiming | undefined;
  return nav?.type === "reload" || nav?.type === "back_forward";
}

export function mountPlace(room: string, o: {
  root: () => ParentNode; // the rows on show: the log's, or an open run's
  log: () => boolean; // rows are on show
  atTail: () => boolean; // following: a reload follows again
  openLog: () => void; // a row is about to be put back: the log opens, and Follow lets the page stand there
  again?: () => boolean;
  linked: () => boolean; // the URL names something to land on
  top?: () => number; // the view's upper edge, for a test
  scrollBy?: (dy: number) => void;
}): Place {
  const top = o.top ?? pinnedTop;
  const scrollBy = o.scrollBy ?? ((dy: number) => window.scrollBy(0, dy));
  const rows = () => [...o.root().querySelectorAll<HTMLElement>("[data-seq]")].map((row) => ({ row, at: row.getBoundingClientRect() })).filter((r) => r.at.height > 0);
  const save = () => {
    const edge = top();
    const all = o.log() && !o.atTail() ? rows() : [];
    const first = all.find((r) => r.at.bottom > edge);
    try {
      // At the page's top there is no place to keep: it starts there anyway.
      if (!first || scrollY === 0) sessionStorage.removeItem(key(room));
      else sessionStorage.setItem(key(room), JSON.stringify({ seq: Number(first.row.dataset.seq), into: Math.round(edge - first.at.top) } satisfies Kept));
    } catch { /* the place is not kept */ }
  };
  let timer: ReturnType<typeof setInterval> | undefined;
  const stop = () => { clearInterval(timer); timer = undefined; };
  const theirs = ["wheel", "touchmove", "keydown", "pointerdown"] as const; // the reader moved first
  addEventListener("pagehide", save);
  for (const t of theirs) addEventListener(t, stop, { passive: true });
  return {
    ready() {
      if (!(o.again ?? reloaded)() || o.linked()) return;
      let kept: Kept | undefined;
      try { kept = JSON.parse(sessionStorage.getItem(key(room)) ?? "null") ?? undefined; } catch { /* unreadable: none */ }
      if (!kept || !Number.isFinite(kept.seq) || !Number.isFinite(kept.into)) return;
      const { seq, into } = kept;
      o.openLog();
      let left = GIVE_UP_MS / TRY_MS;
      let settle = SETTLE;
      const look = () => {
        const r = rows().find((x) => Number(x.row.dataset.seq) === seq);
        if (!r) { if (--left <= 0) stop(); return; }
        const off = r.at.top - top() + into;
        if (Math.abs(off) >= 1) scrollBy(off);
        if (--settle <= 0) stop();
      };
      timer = setInterval(look, TRY_MS);
      look();
    },
    dispose() {
      stop();
      removeEventListener("pagehide", save);
      for (const t of theirs) removeEventListener(t, stop);
    },
  };
}
