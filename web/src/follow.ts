// SPDX-License-Identifier: Apache-2.0

// Follow the tail (DESIGN.md, Transcript): a toggle at the transcript's top, on while a run is on,
// that keeps the view at the bottom as rows arrive. A reader who scrolls up turns it off by doing
// so; rows that arrive then are counted on a chip at the foot of the transcript's column, "3 new
// below", which jumps down and turns Follow back on. Scrolling back to the bottom turns it on again,
// unless the reader turned it off by hand. A run that starts or ends sets it again, as the Run setup
// disclosure follows the run. f toggles it (shortcuts.ts).

import { lastVisibleSeq, rowsAfter } from "./chat";
import { el } from "./controls";
import { icon } from "./icons";

// The page's scroll as Follow reads it: the window's in the page, a fake in a test.
export interface Scroller {
  y(): number; // the scroll offset
  gap(): number; // how far the bottom is below the view
  toBottom(smooth: boolean): void;
  listen(cb: () => void): () => void; // calls cb on every scroll; returns the way to stop
}

// windowScroller is the page's own scroll: the room page scrolls the window, its header and dock sticky.
export function windowScroller(w: Window = window): Scroller {
  const root = () => w.document.documentElement;
  return {
    y: () => w.scrollY,
    gap: () => root().scrollHeight - (w.scrollY + w.innerHeight),
    toBottom: (smooth) => w.scrollTo({ top: root().scrollHeight, behavior: smooth ? "smooth" : "auto" }),
    listen(cb) {
      w.addEventListener("scroll", cb, { passive: true });
      return () => w.removeEventListener("scroll", cb);
    },
  };
}

// reducedMotion is whether the reader asked for less motion: no smooth scroll then.
export const reducedMotion = () => typeof matchMedia === "function" && matchMedia("(prefers-reduced-motion: reduce)").matches;

// Past this distance from the bottom a scroll up is the reader's; nearer, it is the page moving
// under the view (rows leaving the top at the cap).
const NEAR = 48;

export interface Follow {
  button: HTMLButtonElement; // the toggle, beside Narrative/Activity
  chip: HTMLElement; // "N new below", at the foot of the transcript's column
  on(): boolean;
  running(on: boolean): void; // a run is on: Follow's default, set again when it changes
  changed(): void; // the transcript changed: follow it, or count what is new below
  // A state frame's throughSeq. The first is the history the page loaded, never new below; a
  // reconnect's moves nothing (it resends nothing the reader had, and what was missed is new).
  loaded(throughSeq: number): void;
  toggle(): void;
  // The page took the reader somewhere (an approval's link): Follow lets go, as if by hand.
  hold(): void;
  dispose(): void;
}

// o.frame runs a callback before the next paint: a replay of a thousand events scrolls, or counts,
// once, not a thousand times (each reads the layout).
export function mountFollow(chat: HTMLElement, o: { scroller?: Scroller; reduce?: () => boolean; frame?: (cb: () => void) => void } = {}): Follow {
  const s = o.scroller ?? windowScroller();
  const reduce = o.reduce ?? reducedMotion;
  const frame = o.frame ?? ((cb: () => void) => (typeof requestAnimationFrame === "function" ? requestAnimationFrame(cb) : setTimeout(cb, 0)));
  const button = el("button", { type: "button", className: "follow-toggle" });
  button.setAttribute("aria-keyshortcuts", "f");
  const key = el("kbd", { className: "view-key", textContent: "f" });
  key.setAttribute("aria-hidden", "true"); // aria-keyshortcuts says it
  button.append(el("span", { textContent: "Stick to latest" }), key);
  // A zero-height sticky dock, so the chip never moves the rows it floats over.
  const chip = el("div", { className: "follow-dock", hidden: true });
  const jump = el("button", { type: "button", className: "follow-chip" });
  const down = icon("chevron");
  down.classList.add("follow-chip-icon");
  const count = el("span");
  jump.append(down, count);
  chip.append(jump);

  let following = false;
  let byHand = false; // the reader turned it off: only the reader turns it back on
  let anchor = 0; // the last row the reader saw when Follow went off
  let history: number | undefined; // the first state frame's throughSeq: the page's own history
  let was: boolean | undefined;
  let lastY = s.y();
  let lastTall = lastY + s.gap(); // the page's height, less the window's: only the page changes it
  let queued = false;
  let live = true;

  const seen = () => { lastY = s.y(); lastTall = lastY + s.gap(); };
  const show = () => {
    button.setAttribute("aria-pressed", String(following));
    const n = following ? 0 : rowsAfter(chat, Math.max(anchor, history ?? 0));
    chip.hidden = n === 0;
    const words = `${n} new below`;
    if (count.textContent !== words) {
      count.textContent = words;
      jump.setAttribute("aria-label", `${words}: jump to the latest and follow`);
    }
  };
  const set = (on: boolean, hand: boolean, smooth = false) => {
    following = on;
    byHand = !on && hand;
    if (on) s.toBottom(smooth && !reduce());
    else anchor = lastVisibleSeq(chat) ?? 0;
    seen();
    show();
  };
  const toggle = () => set(!following, true, true);
  button.onclick = toggle;
  jump.onclick = () => set(true, true, true);
  const stop = s.listen(() => {
    const y = s.y();
    const gap = s.gap();
    // A view that went up while the page's height changed was moved by the page (the status band grew, a
    // fold closed), not by the reader: it goes back to the bottom.
    const moved = y + gap !== lastTall;
    const up = following && y < lastY && gap > NEAR;
    lastY = y;
    lastTall = y + gap;
    if (up && moved) { s.toBottom(false); seen(); }
    else if (up) set(false, false);
    else if (!following && !byHand && gap <= 1) set(true, false);
  });
  show();
  return {
    button, chip, toggle,
    on: () => following,
    running(on) {
      if (on === was) return;
      was = on;
      set(on, false);
    },
    changed() {
      if (queued) return;
      queued = true;
      frame(() => {
        queued = false;
        if (!live) return;
        if (following) s.toBottom(false);
        else show();
        seen();
      });
    },
    loaded(throughSeq) {
      if (history !== undefined) return;
      history = throughSeq;
      show();
    },
    hold: () => set(false, true),
    dispose() { live = false; stop(); },
  };
}
