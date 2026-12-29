// SPDX-License-Identifier: Apache-2.0

// One line under a finished task's outcome, for the person who started it: what went wrong, then one thing
// to try next time. It is a bonus: on any failure it is not there.

import { actOnTip, answerRoom, fetchRoomAdvice, type RoomAdvice, type Tip } from "./advice-api";
import { button, el } from "./controls";
import { icon } from "./icons";

const ANSWERS: [string, string][] = [
  ["off_course", "Off course"], ["not_done", "Not really done"], ["hard_to_review", "Hard to review"],
  ["other", "Something else"], ["fine", "Nothing was wrong"],
];

const WHY: Record<string, string> = {
  closed: "The pull request was closed without merging.",
  reverted: "The change was reverted.",
  handed_back: "The task was handed back unfinished.",
  changes_asked: "Changes were asked for.",
  human_commits: "Someone pushed commits to the pull request.",
  steered: "People stepped in during the run.",
};

const promptText = (why?: string) => (why && WHY[why] ? `${WHY[why]} What went wrong?` : "What went wrong?");

export function mountAdvice(roomID: string, get: typeof fetch = fetch): { el: HTMLElement; load(): void } {
  const root = el("aside", { className: "advice", hidden: true });
  root.setAttribute("aria-label", "A tip for next time");
  root.setAttribute("aria-live", "polite");
  let loaded = false;
  let current: RoomAdvice | undefined;

  const canChange = (a?: RoomAdvice) => !!a?.answer && a.answer !== "closed" && a.answer !== "stopped" && a.answer !== "fine";
  const changeBtn = () => button("Change", "advice-change", () => question(true));
  const show = (...kids: Node[]) => { root.replaceChildren(...kids); root.hidden = kids.length === 0; };
  const attempt = async (work: () => Promise<void>) => {
    root.querySelectorAll("button").forEach((b) => { b.disabled = true; });
    try { await work(); } catch { show(); }
  };
  const question = (editing = false) => {
    const close = editing && current
      ? button("", "advice-cancel", () => paint(current!))
      : button("", "advice-close", () => void attempt(async () => paint(await answerRoom(roomID, "closed", get))));
    close.setAttribute("aria-label", editing ? "Cancel changing the answer" : "Close the question");
    close.append(icon("x"));
    show(el("span", { className: "advice-text", textContent: promptText(current?.why) }),
      ...ANSWERS.map(([id, label]) => button(label, "advice-answer", () => void attempt(async () => paint(await answerRoom(roomID, id, get))))), close);
  };
  const offer = (t: Tip, changeable: boolean) => {
    if (t.state !== "open") return show();
    const extra = changeable ? [changeBtn()] : [];
    if (t.kept) return show(el("span", { className: "advice-text", textContent: `It will be in your next request on ${t.repository}.` }), ...extra);
    show(el("span", { className: "advice-text", textContent: t.line }),
      button("Add to my next task", "advice-keep", () => void attempt(async () => {
        await actOnTip({ ...t, room: t.room ?? roomID }, "kept", get);
        const kept = { ...t, kept: true };
        if (current) current = { ...current, tip: kept };
        offer(kept, changeable);
      })),
      button("Dismiss", "advice-dismiss", () => void attempt(async () => { await actOnTip({ ...t, room: t.room ?? roomID }, "dismissed", get); show(); })),
      ...extra);
  };
  const paint = (a: RoomAdvice) => {
    current = a;
    if (a.ask) question(false);
    else if (a.tip) offer(a.tip, canChange(a));
    else if (a.answer === "other") show(el("span", { className: "advice-text", textContent: "Noted." }), changeBtn());
    else show();
  };

  return {
    el: root,
    load() {
      if (loaded) return;
      loaded = true;
      fetchRoomAdvice(roomID, get).then(paint, () => show());
    },
  };
}
