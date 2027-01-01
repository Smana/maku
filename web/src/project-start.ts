// SPDX-License-Identifier: Apache-2.0

// What a person decides about a project, on its page: one Start with its amount, a pause, more money, a stop.
// The broker says what a press would cover and who may press (project/v1). A button is there only for whoever may
// press it, and the others read who can. Each press sends what the page showed, so nobody pays for what they did
// not read.

import { SignInRequired } from "./api";
import { busy } from "./busy";
import { askInPlace } from "./confirm-box";
import { button, el } from "./controls";
import { absoluteTime, plural, usd } from "./format";
import { icon } from "./icons";
import type { ProjectMember, ProjectView } from "./projects";
import { explain, post, Refusal } from "./settings-api";

// What the project's Starts approved, and how far it went. moreMicroUSD is there once it is used up: what Add adds.
export interface ProjectAmount { approvedMicroUSD: number; spentMicroUSD: number; leftMicroUSD: number; moreMicroUSD?: number }

// What a Start pressed now begins, and how many issues wait for somebody else, by repository.
export interface ProjectStart {
  issues: { repository: string; issue: number }[]; amountMicroUSD: number; others?: { repository: string; issues: number }[];
}

export type Act = "start" | "add" | "pause" | "resume" | "stop";
export type Press = (act: Act, b: HTMLButtonElement) => void;

const closed = (v: ProjectView): boolean => v.state === "closed";
const usedUp = (v: ProjectView): boolean => !closed(v) && !!v.amount?.moreMicroUSD;
// begun: a Start is in force, so what is left to start has a group of its own.
const begun = (v: ProjectView): boolean => !!v.amount || !!v.notStarted?.length;
const needed = (v: ProjectView): boolean => v.needsYou > 0;

const leftOf = (v: ProjectView): string => `${usd(v.amount!.leftMicroUSD)} of ${usd(v.amount!.approvedMicroUSD)} left`;
const covers = (v: ProjectView): string => `${plural(v.start!.issues.length, "issue")}, up to ${usd(v.start!.amountMicroUSD)}`;

function whoMayStart(...repositories: string[]): string {
  const last = repositories.pop()!;
  return `someone who may start tasks in ${repositories.length > 0 ? `${repositories.join(", ")} and ` : ""}${last}`;
}

// othersWords counts what the viewer may not start, and says who may.
function othersWords(v: ProjectView): string {
  const others = v.start?.others ?? [];
  const n = others.reduce((sum, o) => sum + o.issues, 0);
  if (n === 0) return "";
  const waits = v.start!.issues.length > 0 ? plural(n, "more waits", "more wait") : plural(n, "issue waits", "issues wait");
  return `${waits} for ${whoMayStart(...others.map((o) => o.repository))}.`;
}

// onResume is what the viewer could start if the project were not paused.
const onResume = (v: ProjectView): string => (v.start?.issues.length ? `Once the project is resumed, you can start ${covers(v)}.` : "");

function startButton(v: ProjectView, press: Press): HTMLButtonElement[] {
  if (closed(v) || v.paused || !v.start?.issues.length) return [];
  const b = button(`Start ${covers(v)}`, "start", () => press("start", b));
  if (!needed(v)) b.className = "primary"; // one strong button at a time: what needs the viewer comes first
  return [b];
}

// amountPart is how much of the amount is spent, in figures, then as a bar for the eye.
export function amountPart(v: ProjectView): HTMLElement | undefined {
  if (!v.amount) return undefined;
  const { spentMicroUSD: spent, approvedMicroUSD: approved } = v.amount;
  const out = el("span", { className: "project-amount" });
  const bar = el("span", { className: "meter-bar" });
  bar.setAttribute("aria-hidden", "true");
  const pct = approved > 0 ? Math.round((100 * spent) / approved) : 0;
  bar.style.setProperty("--fill", `${Math.min(100, pct)}%`); // CSSOM: the CSP refuses a style attribute
  if (usedUp(v) || pct >= 100) bar.dataset.level = "over";
  else if (pct >= 80) bar.dataset.level = "warn";
  out.append(el("span", { className: "sr-only", textContent: "Spent " }), el("strong", { textContent: usd(spent) }),
    el("span", { className: "fact-label", textContent: ` of ${usd(approved)}` }), " ", bar);
  return out;
}

// control is the end of the summary line: the Start of a project nobody started, then its pause.
export function control(v: ProjectView, press: Press, now: number): HTMLElement | undefined {
  const out = el("span", { className: "project-control" });
  if (closed(v)) return undefined;
  if (v.paused) {
    const words = el("span", { className: "project-paused" });
    words.append(icon("pause"), ` Paused by @${v.paused.by} · `, el("time", { dateTime: v.paused.at, textContent: absoluteTime(v.paused.at, now) }));
    out.append(words);
    if (v.mayControl) {
      const b = button("Resume project", "resume", () => press("resume", b));
      out.append(b);
    }
  } else if (v.pending && v.mayControl) {
    const b = button("Pause project", "pause", () => press("pause", b));
    out.append(b);
  } else if (!begun(v)) out.append(...startButton(v, press));
  return out.childElementCount > 0 ? out : undefined;
}

// noteWords is the line under the summary: how a Start goes, or what only somebody else can do. Empty when the
// controls say it all.
function noteWords(v: ProjectView): string {
  if (closed(v)) return "";
  const out: string[] = [];
  const control = whoMayStart(v.repository);
  if (v.paused && !v.mayControl) out.push(`Nothing new starts until ${control} resumes it.`);
  if (usedUp(v) && !v.mayControl) out.push(`The amount is used up: ${leftOf(v)}. It takes ${control} to add to it.`);
  if (!begun(v)) {
    if (v.paused) out.push(onResume(v));
    else if (v.start?.issues.length) out.push("Each issue starts once the ones it waits for are done.", v.mayControl ? "You can pause the project at any time." : "");
    out.push(othersWords(v));
  }
  return out.filter(Boolean).join(" ");
}

export function note(v: ProjectView): HTMLElement[] {
  const textContent = noteWords(v);
  return textContent ? [el("p", { className: "project-note", textContent })] : [];
}

// whoPauses is for a viewer who may not: who can, while there is something to hold back.
export const whoPauses = (v: ProjectView): string =>
  !closed(v) && !v.paused && v.pending && !v.mayControl ? `Someone who may start tasks in ${v.repository} can pause this project.` : "";

// amountNeed asks whoever controls the project for more money, or to stop here.
export function amountNeed(v: ProjectView, press: Press): HTMLLIElement[] {
  if (!usedUp(v) || !v.mayControl) return [];
  const li = el("li", { className: "project-need" });
  li.dataset.keep = "need amount";
  const add = button(`Add ${usd(v.amount!.moreMicroUSD!)}`, "add", () => press("add", add));
  add.className = "primary";
  const stop = button("Stop here", "stop", () => press("stop", stop));
  const both = el("div", { className: "project-need-acts" });
  both.append(add, stop);
  li.append(icon("clock"), el("p", { className: "project-need-ask", textContent: "The amount is used up" }),
    el("p", { className: "project-need-why", textContent: `${leftOf(v)}\u00a0· ${plural(v.pending ?? 0, "issue waits for more", "issues wait for more")}` }), both);
  return [li];
}

// unstarted is the group of issues that no Start covers, once the project runs: one button for all of them. said
// stands beside the button, and alone once the last of them started.
export function unstarted(v: ProjectView, { press, said }: ProjectPresses, card: (m: ProjectMember, quiet: boolean) => HTMLLIElement): HTMLElement {
  if (!v.notStarted?.length) return said[1];
  const group = el("section", { className: "project-unstarted" });
  group.dataset.keep = "not started";
  const name = el("h2", { className: "project-step-name", id: "project-unstarted", textContent: "Not started" });
  group.setAttribute("aria-labelledby", name.id);
  const words = closed(v) ? "" : [v.paused ? onResume(v) : "", othersWords(v)].filter(Boolean).join(" ");
  const cards = el("ul", { className: "rooms project-cards" });
  cards.append(...v.notStarted.map((m) => card(m, m.reason === "not_started")));
  group.append(name, ...startButton(v, press), said[1], ...(words ? [el("p", { className: "project-start-note", textContent: words })] : []), cards);
  return group;
}

const DOING: Record<Exclude<Act, "stop">, string> = { start: "Starting…", add: "Adding…", pause: "Pausing…", resume: "Resuming…" };

// doneWords is what a press changed, read from the page that was pressed.
function doneWords(act: Act, v: ProjectView): string {
  switch (act) {
    case "start": return `Started ${covers(v)}. The first tasks appear within a few minutes.`;
    case "add": return `Added ${usd(v.amount!.moreMicroUSD!)}. What waited for it starts on its own.`;
    case "pause": return "Paused. Running work goes on, and nothing new starts.";
    case "resume": return "Resumed. Each issue starts when its turn comes.";
    case "stop": return "Stopped. Running work finishes, and nothing else starts.";
  }
}

// bodyOf is what the person saw: the factory refuses the press when the project is no longer that.
function bodyOf(act: Act, v: ProjectView): unknown {
  if (act === "start") return { issues: v.start!.issues, amountMicroUSD: v.start!.amountMicroUSD };
  if (act === "add") return { amountMicroUSD: v.amount!.moreMicroUSD, approvedMicroUSD: v.amount!.approvedMicroUSD };
  return {};
}

// whyNot is a refusal and what to do next. A broker that did not answer may have done it all the same.
const whyNot = (e: unknown): string => explain(e instanceof Refusal ? e.message : "projects_unavailable");

export interface ProjectPresses {
  press: Press;
  // said are the two lines that tell what came of a press: under the summary, and in the group of issues not
  // started. They stay in the page, so that a screen reader hears them change.
  said: [top: HTMLElement, group: HTMLElement];
  // holds: a press is on its way, or a question is open. The page is not redrawn under it.
  holds(): boolean;
  clear(): void;
}

// projectPresses sends a press of the page in body. view is what the page shows, and redraw reads the project again
// and draws it.
export function projectPresses(o: { id: string; body: HTMLElement; get: typeof fetch; view: () => ProjectView; redraw: () => Promise<void> }): ProjectPresses {
  const line = () => {
    const p = el("p", { className: "project-said", tabIndex: -1 });
    p.setAttribute("role", "status");
    return p;
  };
  const said: [HTMLElement, HTMLElement] = [line(), line()];
  const clear = () => said.forEach((p) => { p.textContent = ""; delete p.dataset.tone; });
  let sending = false;
  // tell says words where the press was made. The focus follows when its button is gone, which brings the words into
  // view, and a key still held presses nothing that the person has not read.
  const tell = (at: HTMLElement, b: HTMLElement, words: string, error = false) => {
    if (error) at.dataset.tone = "error";
    at.textContent = words;
    const on = document.activeElement;
    if (!b.isConnected && (!on || on === document.body || o.body.contains(on))) at.focus();
  };
  const send = async (act: Act, v: ProjectView) => { await post(`/api/projects/${encodeURIComponent(o.id)}/${act}`, bodyOf(act, v), o.get); };

  const press: Press = (act, b) => {
    if (sending) return;
    const v = o.view();
    const at = said[b.closest(".project-unstarted") ? 1 : 0];
    clear();
    if (act === "stop") {
      askInPlace(b, {
        title: "Stop the project here?",
        consequence: `Running work finishes. ${plural(v.pending ?? 0, "issue goes", "issues go")} back to not started, and the ${usd(v.amount!.leftMicroUSD)} left is gone: a later Start brings its own amount.`,
        confirmLabel: "Stop here", tone: "destructive",
        onConfirm: async () => {
          try { await send(act, v); } catch (e) { throw e instanceof SignInRequired ? e : new Error(whyNot(e)); }
          await o.redraw();
          tell(at, b, doneWords(act, v));
        },
      });
      return;
    }
    sending = true;
    void (async () => {
      let refused: unknown;
      try { await busy(b, DOING[act], () => send(act, v)); } catch (e) { refused = e; }
      sending = false;
      await o.redraw();
      if (!refused) tell(at, b, doneWords(act, v));
      else if (!(refused instanceof SignInRequired)) tell(at, b, whyNot(refused), true);
    })();
  };
  return { press, said, clear, holds: () => sending || !!o.body.querySelector(".confirm-box") };
}
