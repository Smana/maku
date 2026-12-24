// SPDX-License-Identifier: Apache-2.0

// The one confirmation: a box in the page that says what will happen and what it may cost, with Confirm
// and Cancel. It never times out, and it stays open with the reason when the act is refused.

import { SignInRequired } from "./api";
import { busy } from "./busy";
import { button, el } from "./controls";

export interface ConfirmBox {
  title: string;
  consequence: string;
  cost?: string;
  confirmLabel: string;
  tone?: "primary" | "destructive";
  fields?: HTMLElement;
  onConfirm: () => Promise<void>;
  onCancel?: () => void;
}

let ids = 0;

export function confirmBox(o: ConfirmBox): HTMLElement {
  const id = `confirm-box-${++ids}`;
  const box = el("div", { className: "confirm-box", tabIndex: -1 });
  box.setAttribute("role", "group");
  box.setAttribute("aria-labelledby", id);
  box.setAttribute("aria-describedby", `${id}-what`);
  const what = el("div", { id: `${id}-what`, className: "confirm-box-what" });
  what.append(el("p", { textContent: o.consequence }));
  if (o.cost) what.append(el("p", { className: "confirm-box-cost", textContent: o.cost }));
  const refused = el("p", { className: "notice confirm-box-error" });
  refused.setAttribute("role", "alert");
  let running = false;
  const yes = button(o.confirmLabel, "confirm-box-confirm", () => {
    if (running) return;
    running = true;
    refused.textContent = "";
    no.disabled = true;
    busy(yes, `${o.confirmLabel}\u2026`, o.onConfirm)
      .catch((e: unknown) => { if (!(e instanceof SignInRequired)) refused.textContent = e instanceof Error ? e.message : String(e); })
      .finally(() => { running = false; no.disabled = false; });
  });
  yes.classList.add(o.tone === "destructive" ? "destructive" : "primary");
  const no = button("Cancel", "confirm-box-cancel", () => o.onCancel?.());
  box.addEventListener("keydown", (e) => {
    if (e.key !== "Escape" || running) return;
    e.preventDefault();
    e.stopPropagation(); // the page's own Escape is not for this
    o.onCancel?.();
  });
  const actions = el("div", { className: "confirm-box-actions" });
  actions.append(yes, no);
  box.append(el("strong", { id, textContent: o.title }), what, ...(o.fields ? [o.fields] : []), refused, actions);
  return box;
}

// stopLessonAsk is the question both the Learning page and a room ask before a lesson is stopped.
export const stopLessonAsk = (id: string) => ({
  title: `Stop ${id}?`,
  consequence: "The next runs no longer read this lesson. You can resume it on the Learning page.",
  confirmLabel: "Stop the lesson",
  tone: "destructive" as const,
});

// askInPlace puts the box where b is, and b back when it is cancelled or done. The keyboard goes to the
// box's first field, else to the box, which reads its title and what will happen; never to Confirm, so
// a held Enter confirms nothing.
export function askInPlace(b: HTMLElement, o: Omit<ConfirmBox, "onCancel">): void {
  let box: HTMLElement;
  const back = () => {
    if (!box.isConnected) return; // the page redrew the block meanwhile
    const had = box.contains(document.activeElement);
    box.replaceWith(b);
    if (had) b.focus();
  };
  box = confirmBox({ ...o, onConfirm: async () => { await o.onConfirm(); back(); }, onCancel: back });
  b.replaceWith(box);
  (box.querySelector<HTMLElement>("input, textarea, select") ?? box).focus();
}
