// SPDX-License-Identifier: Apache-2.0

// What the page pins, measured: the header (with the unsandboxed banner over it) at the top, the
// dock at the foot. app.css decides what is pinned at which size; this publishes the heights on the
// root element as --banner-h, --header-h and --dock-h, zero for a part that scrolls away, so scroll
// targets, keyboard focus and the rail clear exactly what covers the page. A header that scrolls away
// may leave one row behind (pin.ts): the row's height is then the header's.

export interface PinnedParts {
  header: HTMLElement;
  banner?: HTMLElement; // pinned above the header while it shows
  dock?: HTMLElement;
  also?: HTMLElement[]; // parts whose size moves onSize's own measures
  onSize?: () => void;
}

// pinnedTop is how much of the top of the screen is covered: where a scroll lands and reading starts.
export const pinnedTop = (): number => parseFloat(getComputedStyle(document.documentElement).getPropertyValue("--header-h")) || 0;

let current: (() => void) | undefined;
let again: (() => void) | undefined;
let row = 0;

// keepRow says how high the row is that stays when the page's header scrolls away (pin.ts); 0, none.
export function keepRow(height: number): void {
  row = height;
  again?.();
}

// trackPinned measures the parts now and whenever one, or the window, changes size. One page is up at
// a time, so a second call replaces the first. It returns what stops it.
export function trackPinned(p: PinnedParts): () => void {
  current?.();
  current = again = undefined;
  row = 0;
  if (typeof ResizeObserver === "undefined") return () => {};
  const height = (e?: HTMLElement) => (e && !e.hidden && ["sticky", "fixed"].includes(getComputedStyle(e).position) ? e.offsetHeight : 0);
  const size = () => {
    const root = document.documentElement.style;
    const banner = height(p.banner);
    root.setProperty("--banner-h", `${banner}px`);
    root.setProperty("--header-h", `${banner + (height(p.header) || row)}px`);
    root.setProperty("--dock-h", `${height(p.dock)}px`);
    p.onSize?.();
  };
  const ro = new ResizeObserver(size);
  for (const e of [p.header, p.banner, p.dock, ...(p.also ?? [])]) if (e) ro.observe(e);
  addEventListener("resize", size); // a window's height alone can unpin a part without resizing it
  size();
  again = size;
  const stop = () => {
    if (again === size) again = undefined;
    ro.disconnect();
    removeEventListener("resize", size);
  };
  current = stop;
  return stop;
}
