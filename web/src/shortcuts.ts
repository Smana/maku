// SPDX-License-Identifier: Apache-2.0

// The room page's single-key shortcuts (DESIGN.md, Keyboard): none with a modifier, none while focus
// is in a text field, a select or an editable element, none inside an open dialog. Each control a key
// works says so in aria-keyshortcuts; ? opens the list in a native <dialog> that Esc closes.
// e (Narrative or Activity) is transcript-view.ts's own; it is listed here with the others.

import { el } from "./controls";

// typing is whether a key pressed at t would type text: a text field, a select or an editable
// element. A radio, a checkbox or a button takes no text, so a shortcut still works from there.
export function typing(t: EventTarget | null): boolean {
  if (!(t instanceof HTMLElement)) return false;
  if (t.isContentEditable || t.contentEditable === "true" || t.closest('[contenteditable]:not([contenteditable="false"])')) return true;
  if (t instanceof HTMLTextAreaElement || t instanceof HTMLSelectElement) return true;
  return t instanceof HTMLInputElement && !["radio", "checkbox", "button", "submit", "reset", "range", "color", "file"].includes(t.type);
}

// The keys, in the order the help lists them, with what each does.
export const KEYS: readonly (readonly [key: string, words: string])[] = [
  ["n", "Jump to now: the latest activity"],
  ["f", "Follow the transcript's tail, or stop following"],
  ["e", "Switch the transcript between Narrative and Activity"],
  ["[", "Previous run in the path"],
  ["]", "Next run in the path"],
  ["/", "Write a message"],
  ["?", "Show these shortcuts"],
];

// A key's handler says whether it did something: a key with nothing to act on is left to the page.
export type Handlers = Partial<Record<string, () => boolean | void>>;

export interface Shortcuts {
  button: HTMLButtonElement; // "Shortcuts ?", the help's opener for a pointer
  help: HTMLDialogElement;
  open(): void;
  dispose(): void;
}

let mounted = 0;

// mountShortcuts listens on doc for the keys handlers answer, plus ? for its own help, while
// o.active says its page is the one shown (a page replaced but not yet disposed keeps quiet).
export function mountShortcuts(handlers: Handlers, o: { doc?: Document; active?: () => boolean } = {}): Shortcuts {
  const doc = o.doc ?? document;
  const active = o.active ?? (() => true);
  const help = el("dialog", { className: "keys-help" }) as HTMLDialogElement;
  const title = el("h2", { textContent: "Keyboard shortcuts", id: `keys-help-${++mounted}` });
  help.setAttribute("aria-labelledby", title.id);
  const list = el("dl", { className: "keys-list" });
  for (const [key, words] of KEYS) {
    const dt = el("dt");
    dt.append(el("kbd", { textContent: key }));
    list.append(dt, el("dd", { textContent: words }));
  }
  const note = el("p", { className: "keys-note", textContent: "Not while you type in a field. Esc closes this." });
  const close = el("form", { method: "dialog" }) as HTMLFormElement;
  close.append(el("button", { type: "submit", textContent: "Close" }));
  help.append(title, list, note, close);
  doc.body.append(help);

  const open = () => {
    if (help.open) return;
    if (typeof help.showModal === "function") help.showModal();
    else help.setAttribute("open", ""); // a DOM without the dialog API (a test's)
  };
  const button = el("button", { type: "button", className: "keys-button" }) as HTMLButtonElement;
  button.setAttribute("aria-keyshortcuts", "?");
  const hint = el("kbd", { className: "view-key", textContent: "?" });
  hint.setAttribute("aria-hidden", "true");
  button.append(el("span", { textContent: "Shortcuts" }), hint);
  button.onclick = open;

  const keys: Handlers = { ...handlers, "?": open };
  const onKey = (e: KeyboardEvent) => {
    if (e.ctrlKey || e.metaKey || e.altKey || e.isComposing || e.defaultPrevented) return;
    const act = Object.hasOwn(keys, e.key) ? keys[e.key] : undefined;
    if (!act || typing(e.target) || !active()) return;
    if (e.target instanceof Element && e.target.closest("dialog[open]")) return;
    if (act() === false) return;
    e.preventDefault();
  };
  doc.addEventListener("keydown", onKey);
  return { button, help, open, dispose: () => { doc.removeEventListener("keydown", onKey); help.remove(); } };
}
