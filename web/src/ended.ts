// SPDX-License-Identifier: Apache-2.0

// What the room's column shows, on body's data-show (app.css hides the rest):
//   wait     the state, the history or the summary is still on its way: grey shapes, no log
//   log      the log alone: a live room, one between two runs, or one whose summary failed
//   outcome  an ended room as it opens: the outcome and one row per run, the log folded
//   both     the outcome above the log: the reader opened it, or a run ended under them
// The view is chosen once. After that only the reader folds the log, and only a new run hides the
// outcome: the page never folds what someone is reading. The log stays in the page, folded, and its
// own announcing is off (announce.ts), so opening it reads nothing out.

import type { RoomEvent } from "./conn";
import { el } from "./controls";
import { isEnded, renderOutcome } from "./outcome";
import { mountRunList } from "./run-list";
import type { Summary } from "./summary";

// How long an ended room waits for a history or a summary that does not come.
export const WAIT_MS = 5000;

export interface Ended {
  el: HTMLElement; // the outcome and the runs, above the transcript's own head
  state(running: boolean, throughSeq: number): void; // a state frame
  history(last: number): void; // the last seq the page holds
  summary(s: Summary | undefined): void; // undefined: the read failed
  apply(e: RoomEvent): void;
  running(on: boolean): void;
  openLog(): boolean; // a link into the log; false when it was open already
  dispose(): void;
}

export function mountEnded(body: HTMLElement, transcript: HTMLElement, o: {
  select: (run: string) => void; show: (seq: number) => void; you: () => string | undefined;
  opened: () => void; // the reader, or a link, opened the log
  login?: (principal: string) => string | undefined;
  painted?: () => void; // data-show may have changed
  chosen?: () => void; // the view is chosen: the column shows what it will show
  below?: HTMLElement; // optional line between outcome and run list (recommendations)
}): Ended {
  const root = el("div", { className: "ended" });
  const outcome = el("section");
  const list = mountRunList(o);
  const toggle = el("button", { type: "button", className: "log-toggle" });
  root.append(outcome, ...(o.below ? [o.below] : []), list.el, toggle);
  root.tabIndex = -1; // the skip link's target while the log is folded
  transcript.before(root);

  let chosen = false;
  let log = false; // the log is open
  let ended = false;
  let isRunning = false;
  let through: number | undefined;
  let last = 0;
  let sum: Summary | undefined | null = null; // null: no answer yet

  const paint = () => {
    const now = !chosen ? "wait" : !ended ? "log" : log ? "both" : "outcome";
    if (body.dataset.show !== now) body.dataset.show = now;
    toggle.textContent = log ? "Hide the log" : "Show the whole log";
    toggle.setAttribute("aria-expanded", String(log));
    o.painted?.();
  };
  const choose = (late = false) => {
    if (chosen || through === undefined) return;
    if (!isRunning && !late && (sum === null || last < through)) return;
    chosen = true;
    clearTimeout(timer);
    ended = !isRunning && !!sum && isEnded(sum);
    if (!ended) log = true;
    queueMicrotask(() => o.chosen?.()); // once painted
  };
  const refresh = () => { choose(); paint(); };
  const timer = setTimeout(() => { choose(true); paint(); }, WAIT_MS);
  const openLog = () => {
    if (log) return false;
    choose(true); // the link does not wait for the history
    log = true;
    paint();
    o.opened();
    return true;
  };
  toggle.onclick = () => {
    if (openLog()) return;
    log = false;
    paint();
    root.scrollIntoView?.({ block: "nearest" });
  };
  paint();

  return {
    el: root,
    state(on, throughSeq) { through ??= throughSeq; isRunning = on; refresh(); },
    history(n) { last = Math.max(last, n); if (!chosen) refresh(); },
    summary(s) {
      sum = s ?? sum ?? undefined;
      if (s) {
        renderOutcome(outcome, s);
        list.set(s.flow?.nodes ?? []);
        if (chosen) ended = !isRunning && isEnded(s);
      }
      refresh();
    },
    apply(e) { list.apply(e); },
    running(on) {
      if (on === isRunning) return;
      isRunning = on;
      if (on) { ended = false; if (chosen) log = true; }
      refresh();
    },
    openLog,
    dispose() { clearTimeout(timer); },
  };
}
