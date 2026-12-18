// SPDX-License-Identifier: Apache-2.0

// The transcript's two views, chosen at its top by a segmented control (DESIGN.md, Transcript).
// Narrative, the default, reads as the conversation: the prose, one folded line per step, human
// messages, handoffs, verdicts and failures (a failed step still opens itself). Activity is the
// whole record: every step open, and the boilerplate and plumbing rows Narrative leaves out. The
// choice is the reader's, kept in localStorage; e toggles it when focus is in no text field.

import { applyView, type TranscriptView } from "./chat";
import { el } from "./controls";

export const VIEW_KEY = "maku.transcript.view";

let mounted = 0;

const views: [TranscriptView, string, string][] = [
  ["narrative", "Narrative", "Narrative view: one line per step"],
  ["activity", "Activity", "Activity view: every step open, with the room's plumbing"],
];

// readView is the stored view, or Narrative when unset, unknown or unreadable (a throwing
// Storage, as in Safari's private mode).
export function readView(store: Storage = localStorage): TranscriptView {
  try {
    return store.getItem(VIEW_KEY) === "activity" ? "activity" : "narrative";
  } catch {
    return "narrative";
  }
}

function storeView(v: TranscriptView, store: Storage) {
  try {
    store.setItem(VIEW_KEY, v);
  } catch {
    // Non-fatal: the view holds for this page, it just won't persist.
  }
}

// typing is whether a key pressed at t would type text: a text field or an editable element. A
// radio, a checkbox or a button takes no text, so e still toggles from there.
function typing(t: EventTarget | null): boolean {
  if (!(t instanceof HTMLElement)) return false;
  if (t.isContentEditable || t.contentEditable === "true") return true;
  if (t instanceof HTMLTextAreaElement || t instanceof HTMLSelectElement) return true;
  return t instanceof HTMLInputElement && !["radio", "checkbox", "button", "submit", "reset", "range", "color", "file"].includes(t.type);
}

export interface TranscriptViewControl {
  el: HTMLElement;
  // The transcript's h2, visually hidden: the page's outline and the skip link's target.
  heading: HTMLElement;
  view(): TranscriptView;
  dispose(): void;
}

// mountTranscriptView builds the control for root, the element whose data-view the transcript
// reads (chat.ts viewOf), sets root to the stored view, and listens for e on the document.
export function mountTranscriptView(root: HTMLElement, o: { store?: Storage; doc?: Document } = {}): TranscriptViewControl {
  const store = o.store ?? localStorage;
  const doc = o.doc ?? document;
  const box = el("div", { className: "transcript-view" });
  const heading = el("h2", { className: "sr-only", textContent: "Transcript", id: `transcript-title-${++mounted}` });
  heading.tabIndex = -1;
  const group = el("fieldset", { className: "view-toggle" });
  group.append(el("legend", { textContent: "Transcript view" }));
  const radios = new Map<TranscriptView, HTMLInputElement>();
  for (const [value, label] of views) {
    const r = el("input", { type: "radio", name: "transcript-view", value });
    r.setAttribute("aria-keyshortcuts", "e");
    radios.set(value, r);
    const l = el("label", { className: "seg" });
    l.append(r, el("span", { textContent: label }));
    group.append(l);
  }
  // The key, shown for the eye; aria-keyshortcuts says it to assistive tech.
  const hint = el("kbd", { className: "view-key", textContent: "e" });
  hint.setAttribute("aria-hidden", "true");
  const live = el("span", { className: "view-live" });
  live.setAttribute("role", "status");
  live.setAttribute("aria-live", "polite");
  box.append(heading, group, hint, live);

  let current: TranscriptView = readView(store);
  const set = (v: TranscriptView, announce: boolean) => {
    current = v;
    radios.get(v)!.checked = true;
    applyView(root, v);
    if (announce) {
      storeView(v, store);
      live.textContent = views.find(([k]) => k === v)![2];
    }
  };
  set(current, false);
  group.addEventListener("change", (e) => {
    const v = (e.target as HTMLInputElement).value as TranscriptView;
    if (v !== current) set(v, true);
  });
  const onKey = (e: KeyboardEvent) => {
    if (e.key !== "e" || e.ctrlKey || e.metaKey || e.altKey || e.isComposing || e.defaultPrevented || typing(e.target)) return;
    e.preventDefault();
    set(current === "narrative" ? "activity" : "narrative", true);
  };
  doc.addEventListener("keydown", onKey);
  return { el: box, heading, view: () => current, dispose: () => doc.removeEventListener("keydown", onKey) };
}
