// SPDX-License-Identifier: Apache-2.0

// The dock's two heights (DESIGN.md, Dock). At rest it is one line: the composer's field and the
// connection. It opens where the reader goes to write (focus, "/", a draft, a note the page puts in
// the field) and stays open while the composer holds something to read or to send. The field is the
// same element in both: only the attribute data-rest changes, and app.css hides the rest.

import { el } from "./controls";

export interface Dock {
  sync(): void; // the composer changed without an event of its own: a prefilled note, a role change
  dispose(): void;
}

// onResize is called when the dock's height changes: the page that follows its tail returns to it.
export function mountDock(dock: HTMLElement, composer: HTMLElement, onResize: () => void): Dock {
  const text = () => composer.querySelector<HTMLTextAreaElement>("textarea");
  const holds = () => !!text()?.value || composer.querySelector('[aria-busy="true"]') !== null ||
    [...composer.querySelectorAll<HTMLElement>(".notice, .steer-receipt, .composer-count")].some((e) => !e.hidden && !!e.textContent);
  const sync = () => {
    const field = composer.querySelector(".composer-field");
    if (field && !field.querySelector("kbd")) {
      const key = el("kbd", { className: "view-key composer-slash", textContent: "/" });
      key.setAttribute("aria-hidden", "true"); // the field's aria-keyshortcuts says it
      field.append(key);
    }
    const rest = !!field && !composer.hidden && !composer.contains(document.activeElement) && !holds();
    if (rest === dock.hasAttribute("data-rest")) return;
    dock.toggleAttribute("data-rest", rest);
    onResize();
  };
  // A press elsewhere takes the focus before it lands. Folding then would move the page under the
  // pointer, and the click would miss: the dock waits for the press to end.
  let pressed = false;
  const later = () => { setTimeout(() => { if (!pressed) sync(); }, 0); };
  const down = (e: Event) => { pressed = !composer.contains(e.target as Node); };
  const up = () => { pressed = false; later(); };
  const escape = (e: KeyboardEvent) => {
    if (e.key === "Escape" && !holds()) (document.activeElement as HTMLElement | null)?.blur();
  };
  addEventListener("pointerdown", down, true);
  addEventListener("pointerup", up, true);
  addEventListener("pointercancel", up, true);
  composer.addEventListener("focusin", sync);
  composer.addEventListener("focusout", later);
  composer.addEventListener("input", sync);
  composer.addEventListener("keydown", escape);
  // The composer says things on its own time (an ack, a receipt, a refusal): each is a change to read.
  const seen = new MutationObserver(later);
  seen.observe(composer, { subtree: true, childList: true, characterData: true, attributes: true, attributeFilter: ["hidden", "aria-busy"] });
  // The field grows with its text, and the session opens: heights no attribute here tells of.
  const ro = typeof ResizeObserver === "undefined" ? undefined : new ResizeObserver(onResize);
  ro?.observe(dock);
  sync();
  return {
    sync,
    dispose() {
      removeEventListener("pointerdown", down, true);
      removeEventListener("pointerup", up, true);
      removeEventListener("pointercancel", up, true);
      composer.removeEventListener("focusin", sync);
      composer.removeEventListener("focusout", later);
      composer.removeEventListener("input", sync);
      composer.removeEventListener("keydown", escape);
      seen.disconnect();
      ro?.disconnect();
    },
  };
}
