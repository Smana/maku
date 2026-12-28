// SPDX-License-Identifier: Apache-2.0

// One line under a finished task's outcome, for the person who started it: what went wrong, then one thing
// to try next time. It is a bonus: on any failure it is not there.

import { actOnTip, answerRoom, failed, fetchRoomAdvice, keptLine, type RoomAdvice, type Tip, tipsChanged } from "./advice-api";
import { button, el } from "./controls";
import { icon } from "./icons";
import { outLink } from "./links";

const ANSWERS: [string, string][] = [
  ["off_course", "Off course"], ["not_done", "Not really done"], ["hard_to_review", "Hard to review"], ["other", "Something else"], ["fine", "Nothing"],
];
const WHY: Record<string, string> = {
  closed: "The pull request was closed without merging.",
  reverted: "The change was reverted.",
  handed_back: "Maku handed this back unfinished.",
  changes_asked: "Someone asked for changes.",
  human_commits: "Someone pushed commits to the pull request.",
  steered: "People stepped in during a run.",
};

export function mountAdvice(roomID: string, get: typeof fetch = fetch): { el: HTMLElement; load(): void } {
  const root = el("aside", { className: "advice", hidden: true, tabIndex: -1 });
  root.setAttribute("aria-label", "After this task");
  root.setAttribute("aria-live", "polite");
  let loaded = false;
  let current: RoomAdvice | undefined;

  const canChange = (a?: RoomAdvice) => !!a?.answer && a.answer !== "closed" && a.answer !== "stopped";
  const words = (textContent: string) => el("span", { className: "advice-text", textContent });
  const changeBtn = () => button("Change", "advice-change", () => { question(true); root.focus(); });
  const show = (...kids: Node[]) => { root.replaceChildren(...kids); root.hidden = kids.length === 0; };
  // attempt runs one press. What it paints takes the focus the pressed button had; a failure leaves the
  // line as it was, and says so.
  const attempt = async (work: () => Promise<void>) => {
    const buttons = [...root.querySelectorAll("button")];
    root.querySelector(".advice-failed")?.remove();
    buttons.forEach((b) => { b.disabled = true; });
    try {
      await work();
      if (!root.hidden) root.focus();
      document.dispatchEvent(new Event(tipsChanged));
    } catch {
      buttons.forEach((b) => { b.disabled = false; });
      root.append(el("span", { className: "advice-failed", textContent: failed }));
    }
  };
  const answer = (id: string) => () => void attempt(async () => paint(await answerRoom(roomID, id, get), true));
  const question = (editing = false) => {
    const close = editing && current
      ? button("", "advice-cancel", () => { paint(current!, true); root.focus(); })
      : button("", "advice-close", answer("closed"));
    close.setAttribute("aria-label", editing ? "Cancel changing the answer" : "Close the question");
    close.append(icon("x"));
    const why = editing ? "" : WHY[current?.why ?? ""] ?? "";
    show(words(`${why} What went wrong?`.trim()), ...ANSWERS.map(([id, label]) => button(label, "advice-answer", answer(id))), close);
  };
  const offer = (t: Tip, changeable: boolean) => {
    if (t.state !== "open") return show();
    const extra = changeable ? [changeBtn()] : [];
    if (t.kept) return show(words(keptLine(t)), ...extra);
    const here = { ...t, room: t.room ?? roomID };
    const line = words(`${t.line} `);
    line.append(outLink("Source", t.source));
    show(line,
      button("Add to my next task", "advice-keep", () => void attempt(async () => {
        await actOnTip(here, "kept", get);
        const kept = { ...t, kept: true };
        if (current) current = { ...current, tip: kept };
        offer(kept, changeable);
      })),
      button("Dismiss", "advice-dismiss", () => void attempt(async () => { await actOnTip(here, "dismissed", get); show(); })),
      ...extra);
  };
  // answered: the person has just said it, so an answer that brings no tip is acknowledged once.
  const paint = (a: RoomAdvice, answered = false) => {
    current = a;
    if (a.ask) question(false);
    else if (a.tip) offer(a.tip, canChange(a));
    else if (a.answer === "other" || answered && canChange(a)) show(words("Noted."), changeBtn());
    else show();
  };

  return {
    el: root,
    load() {
      if (loaded) return;
      loaded = true;
      fetchRoomAdvice(roomID, get).then((a) => paint(a), () => show());
    },
  };
}
