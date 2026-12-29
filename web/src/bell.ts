// SPDX-License-Identifier: Apache-2.0

// The bell: the person's own tips, open and past, and two switches. Hidden until at least one tip exists;
// a dot says an open tip has not been seen, and opening the panel clears it. Nothing in it is urgent, so
// there is no number. It adds nothing when the install has recommendations off.

import { actOnTip, type Advice, failed, fetchAdvice, keptLine, markTipsSeen, setSwitches, type Tip, tipsChanged } from "./advice-api";
import { button, el } from "./controls";
import { disclosure } from "./disclosure";
import { icon } from "./icons";
import { fetchInstall } from "./install-banner";
import { outLink } from "./links";

const DID = { open: "", used: "Used", dismissed: "Dismissed" } as const;

export function mountBell(host: HTMLElement, get: typeof fetch = fetch): void {
  const slot = el("div", { className: "bell" });
  slot.hidden = true;
  host.append(slot);
  // With no tip yet it waits: a tip offered on this page brings the bell without a reload.
  const start = async () => {
    const install = await fetchInstall(get);
    if (!install?.capabilities?.recommendations) { slot.remove(); return; }
    let advice = await fetchAdvice(get);
    if (!advice.tips.length) { document.addEventListener(tipsChanged, () => void start().catch(() => slot.remove()), { once: true }); return; }
    const btn = button("", "bell", () => {});
    btn.append(icon("bell"), el("span", { className: "bell-name", textContent: "Recommendations" }));
    const panel = el("div", { className: "bell-panel" });
    const mark = () => {
      const fresh = advice.tips.some((t) => t.new);
      btn.toggleAttribute("data-new", fresh);
      btn.setAttribute("aria-label", fresh ? "Recommendations, something new" : "Recommendations");
    };
    const notice = el("p", { className: "hint", tabIndex: -1 });
    notice.setAttribute("role", "status");
    const paint = (said = "") => {
      mark();
      notice.textContent = said || "Only you see these.";
      panel.replaceChildren(notice, ...contents(advice, act, flip));
    };
    const act = (t: Tip, what: "kept" | "dismissed") => {
      void actOnTip(t, what, get).then(async () => {
        advice = await fetchAdvice(get);
        paint(what === "kept" ? keptLine(t) : "Dismissed.");
      }).catch(() => paint(failed)).then(() => notice.focus());
    };
    const flip = (v: { ask: boolean; start: boolean }) => {
      const before = advice;
      advice = { ...advice, ...v };
      void setSwitches(v, get).catch(() => { advice = before; paint(failed); });
    };
    paint();
    disclosure(btn, panel);
    btn.addEventListener("click", () => {
      if (panel.hidden || !advice.tips.some((t) => t.new)) return;
      advice = { ...advice, tips: advice.tips.map((t) => ({ ...t, new: false })) };
      mark();
      void markTipsSeen(get).catch(() => {});
    });
    slot.append(btn, panel);
    slot.hidden = false;
    document.addEventListener(tipsChanged, () => { void fetchAdvice(get).then((a) => { advice = a; paint(); }).catch(() => {}); });
  };
  void start().catch(() => slot.remove());
}

function contents(a: Advice, act: (t: Tip, what: "kept" | "dismissed") => void, flip: (v: { ask: boolean; start: boolean }) => void): HTMLElement[] {
  const out: HTMLElement[] = [];
  for (const [title, tips] of [["Open", a.tips.filter((t) => t.state === "open")], ["History", a.tips.filter((t) => t.state !== "open")]] as const) {
    if (!tips.length) continue;
    const section = el("section");
    section.append(el("h2", { textContent: title }));
    for (const repository of new Set(tips.map((t) => t.repository))) {
      const list = el("ul");
      for (const t of tips.filter((x) => x.repository === repository)) list.append(row(t, act));
      section.append(el("h3", { textContent: repository }), list);
    }
    out.push(section);
  }
  out.push(renderAdviceSwitches(a, flip));
  return out;
}

// renderAdviceSwitches is shared by the bell panel and /system so users can turn recommendations off
// before any tip exists.
export function renderAdviceSwitches(a: Pick<Advice, "ask" | "start">, flip: (v: { ask: boolean; start: boolean }) => void, cls = "bell-switches"): HTMLElement {
  const ask = check("ask", "After a task, ask what went wrong or suggest a tip", a.ask);
  const start = check("start", "When I start a task, show a tip", a.start);
  const changed = () => flip({ ask: ask.input.checked, start: start.input.checked });
  ask.input.onchange = changed;
  start.input.onchange = changed;
  const switches = el("div", { className: cls });
  switches.append(ask.label, start.label);
  return switches;
}

function row(t: Tip, act: (t: Tip, what: "kept" | "dismissed") => void): HTMLElement {
  const li = el("li");
  li.append(el("span", { textContent: t.line }));
  if (t.room) li.append(el("a", { href: `/r/${t.room}`, textContent: "Task" }));
  li.append(outLink("Source", t.source));
  if (t.state !== "open") li.append(el("span", { className: "hint", textContent: DID[t.state] }));
  else {
    if (!t.kept) li.append(button("Add to my next task", "bell-keep", () => act(t, "kept")));
    li.append(button("Dismiss", "bell-dismiss", () => act(t, "dismissed")));
  }
  return li;
}

function check(name: string, text: string, on: boolean): { label: HTMLElement; input: HTMLInputElement } {
  const input = el("input", { type: "checkbox", name, checked: on });
  const label = el("label");
  label.append(input, ` ${text}`);
  return { label, input };
}
