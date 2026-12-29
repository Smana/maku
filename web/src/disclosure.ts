// SPDX-License-Identifier: Apache-2.0

// A button that shows a panel over the page. The panel closes on Escape, with the focus back on the
// button, on a press elsewhere, and when the focus leaves both. It is no ARIA menu: it may hold
// links, fields and buttons alike.

// inWindow is how far a box from left to right must slide to sit 8 px inside a window this wide; the
// left edge wins when the box is wider than the window.
export function inWindow(left: number, right: number, width: number, gap = 8): number {
  const dx = Math.min(0, width - gap - right);
  return left + dx < gap ? gap - left : dx;
}

export interface Disclosure { show(on: boolean): void }

export function disclosure(btn: HTMLButtonElement, panel: HTMLElement): Disclosure {
  btn.setAttribute("aria-expanded", "false");
  panel.hidden = true;
  const inside = (n: EventTarget | null) => n instanceof Node && (panel.contains(n) || btn.contains(n));
  // The panel hangs from its button, which a wrapped row may leave at either side of the window: it
  // slides by what would leave it.
  const place = () => {
    panel.style.translate = "";
    const r = panel.getBoundingClientRect();
    const dx = inWindow(r.left, r.right, document.documentElement.clientWidth);
    if (dx) panel.style.translate = `${dx}px 0`;
  };
  // The press's own path, not the page as it is now: a panel that repaints on a press has already
  // removed the button pressed when this runs.
  const away = (e: Event) => { if (!e.composedPath().some((n) => n === panel || n === btn)) show(false); };
  const show = (on: boolean) => {
    panel.hidden = !on;
    btn.setAttribute("aria-expanded", String(on));
    if (on) {
      place();
      document.addEventListener("click", away);
      addEventListener("resize", place);
      panel.querySelector<HTMLElement>("a:not([hidden]), button, select, input")?.focus();
    } else {
      document.removeEventListener("click", away);
      removeEventListener("resize", place);
    }
  };
  btn.addEventListener("click", () => show(panel.hidden));
  for (const e of [btn, panel]) {
    e.addEventListener("keydown", (ev) => {
      if ((ev as KeyboardEvent).key !== "Escape" || panel.hidden) return;
      ev.preventDefault();
      show(false);
      btn.focus();
    });
    // relatedTarget is null when the window, not the reader, takes the focus away.
    e.addEventListener("focusout", (ev) => {
      const to = (ev as FocusEvent).relatedTarget;
      if (to && !inside(to)) show(false);
    });
  }
  return { show };
}
