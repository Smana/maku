// SPDX-License-Identifier: Apache-2.0

// The bell: a line for each problem of the person's own that repeats on a repository, their tips, open and
// past, and two switches. Hidden until there is one or the other; a dot says something in it has not been
// seen, and opening the panel clears it. Nothing in it is urgent, so there is no number. It adds nothing
// when the install has recommendations off.

import { actOnTip, type Advice, failed, fetchAdvice, keptLine, markTipsSeen, painWords, setSwitches, type Tip, tipsChanged } from "./advice-api";
import { button, el } from "./controls";
import { disclosure } from "./disclosure";
import { icon } from "./icons";
import { fetchInstall } from "./install-banner";
import { outLink } from "./links";
import { repoPath } from "./summary";

// Set while the bell has something to say: the next page keeps its place in the header, so that the links
// beside it stay where they are when it comes.
const PLACE_KEY = "maku:bell";

function hasBellPlace(): boolean {
  try { return localStorage.getItem(PLACE_KEY) !== null; } catch { return false; }
}

function setBellPlace(on: boolean): void {
  try {
    if (on) localStorage.setItem(PLACE_KEY, "1");
    else localStorage.removeItem(PLACE_KEY);
  } catch { /* Restricted storage: still show the bell once data arrives. */ }
}

type Act = (t: { repository: string; entry: string }, what: "kept" | "dismissed", said: string) => void;

const DID = { open: "", used: "Used", dismissed: "Dismissed" } as const;
const hasItems = (a: Advice) => a.tips.length > 0 || a.repeated.length > 0;

export function mountBell(host: HTMLElement, get: typeof fetch = fetch): void {
  const slot = el("div", { className: "bell" });
  slot.hidden = !hasBellPlace();
  host.append(slot);
  // With no tip yet it waits: a tip offered on this page brings the bell without a reload.
  const start = async () => {
    const install = await fetchInstall(get);
    if (!install?.capabilities?.recommendations) { setBellPlace(false); slot.remove(); return; }
    let advice = await fetchAdvice(get);
    slot.hidden = !hasItems(advice);
    if (slot.hidden) {
      setBellPlace(false);
      document.addEventListener(tipsChanged, () => void start().catch(() => slot.remove()), { once: true });
      return;
    }
    setBellPlace(true);
    const btn = button("", "bell", () => {});
    btn.append(icon("bell"), el("span", { className: "bell-name", textContent: "Recommendations" }));
    const panel = el("div", { className: "bell-panel" });
    const mark = () => {
      const fresh = unseen(advice);
      btn.toggleAttribute("data-new", fresh);
      btn.setAttribute("aria-label", fresh ? "Recommendations, something new" : "Recommendations");
    };
    const notice = el("p", { className: "hint", tabIndex: -1 });
    notice.setAttribute("role", "status");
    const paint = (said = "") => {
      mark();
      notice.textContent = said;
      panel.replaceChildren(notice, ...contents(advice, act, flip));
    };
    const notifyOthers = () => document.dispatchEvent(new CustomEvent(tipsChanged, { detail: slot }));
    const act: Act = (t, what, said) => {
      void actOnTip(t, what, get).then(async () => {
        advice = await fetchAdvice(get);
        setBellPlace(hasItems(advice));
        paint(said);
        notifyOthers();
      }).catch(() => paint(failed)).then(() => notice.focus());
    };
    const flip = (v: { ask: boolean; start: boolean }) => {
      const before = advice;
      advice = { ...advice, ...v };
      void setSwitches(v, get).then(notifyOthers).catch(() => { advice = before; paint(failed); });
    };
    paint();
    disclosure(btn, panel);
    btn.addEventListener("click", () => {
      if (panel.hidden || !unseen(advice)) return;
      const seen = <T>(x: T) => ({ ...x, new: false });
      advice = { ...advice, tips: advice.tips.map(seen), repeated: advice.repeated.map(seen) };
      mark();
      void markTipsSeen(get).then(notifyOthers).catch(() => {});
    });
    slot.append(btn, panel);
    document.addEventListener(tipsChanged, (e) => {
      if (e instanceof CustomEvent && e.detail === slot) return;
      void fetchAdvice(get).then((a) => { advice = a; setBellPlace(hasItems(a)); paint(); }).catch(() => {});
    });
  };
  void start().catch(() => slot.remove());
}

const unseen = (a: Advice) => [...a.tips, ...a.repeated].some((x) => x.new);

function contents(a: Advice, act: Act, flip: (v: { ask: boolean; start: boolean }) => void): HTMLElement[] {
  const out: HTMLElement[] = [];
  if (a.repeated.length) {
    const section = el("section"), list = el("ul");
    for (const r of a.repeated) {
      const li = el("li");
      li.append(el("span", { textContent: `${r.count} tasks on ${r.repository} ${painWords[r.pain] ?? "hit the same problem"} in the last 30 days, yours among them.` }),
        el("a", { href: `/policies/${repoPath(r.repository)}?tab=suggestions`, textContent: "See the suggestion" }),
        button("Hide", "bell-hide", () => act(r, "dismissed", "Hidden from your bell for 90 days.")));
      list.append(li);
    }
    section.append(el("h2", { textContent: "Problems that repeat" }), list);
    out.push(section);
  }
  if (a.tips.length) out.push(el("p", { className: "hint", textContent: "Only you see these tips." }));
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

function row(t: Tip, act: Act): HTMLElement {
  const li = el("li");
  li.append(el("span", { textContent: t.line }));
  if (t.room) li.append(el("a", { href: `/r/${t.room}`, textContent: "Task" }));
  li.append(outLink("Source", t.source));
  if (t.state !== "open") li.append(el("span", { className: "hint", textContent: DID[t.state] }));
  else {
    if (!t.kept) li.append(button("Add to my next task", "bell-keep", () => act(t, "kept", keptLine(t))));
    li.append(button("Dismiss", "bell-dismiss", () => act(t, "dismissed", "Dismissed.")));
  }
  return li;
}

function check(name: string, text: string, on: boolean): { label: HTMLElement; input: HTMLInputElement } {
  const input = el("input", { type: "checkbox", name, checked: on });
  const label = el("label");
  label.append(input, ` ${text}`);
  return { label, input };
}
