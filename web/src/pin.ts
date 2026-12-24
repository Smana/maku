// SPDX-License-Identifier: Apache-2.0

// Where the header scrolls away (app.css: a narrow or a short window), Stop would go with it, and the
// resting dock hides the session. While a run is live, the band's row that holds Stop and Needs you
// then stays at the top of the screen (DESIGN.md, Now band). It is the same row and the same Stop,
// taken out of the flow by app.css; slot keeps its place, so nothing under it moves.

import { keepRow } from "./pinned";

const EDGE = 6; // the pinned row's own padding: it pins where it would start to be cut
const LINE = 57; // its height at rest, its border counted

export interface Pin {
  refresh(): void; // a run started or ended
  dispose(): void;
}

// slot holds the row, its only child; live is whether a run is on. The row's height is published while
// it may be pinned, not only once it is: a jump down the page meets it.
export function mountPin(header: HTMLElement, slot: HTMLElement, live: () => boolean): Pin {
  const row = slot.firstElementChild as HTMLElement;
  const offered = () => slot.querySelector(".stop-control:not([hidden])") !== null;
  let height = 0;
  const set = (may: boolean) => {
    const box = slot.getBoundingClientRect();
    const above = parseFloat(document.documentElement.style.getPropertyValue("--banner-h")) || 0;
    const on = may && box.top < above + EDGE;
    if (on !== row.hasAttribute("data-pinned")) {
      slot.style.width = on ? `${box.width}px` : "";
      slot.style.height = on ? `${box.height}px` : "";
      row.toggleAttribute("data-pinned", on);
    }
    const now = !may ? 0 : on ? row.offsetHeight || LINE : LINE;
    if (now === height) return;
    height = now;
    keepRow(height);
  };
  const refresh = () => set(live() && offered() && getComputedStyle(header).position !== "sticky");
  addEventListener("scroll", refresh, { passive: true });
  addEventListener("resize", refresh);
  const stop = new MutationObserver(refresh); // Stop comes, goes, or asks to be confirmed
  stop.observe(slot, { subtree: true, childList: true, attributes: true, attributeFilter: ["hidden"] });
  refresh();
  return {
    refresh,
    dispose() {
      removeEventListener("scroll", refresh);
      removeEventListener("resize", refresh);
      stop.disconnect();
      set(false);
    },
  };
}
