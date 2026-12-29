// SPDX-License-Identifier: Apache-2.0

// The repository page's Suggestions tab: what Maku suggests for the whole repository. Fixes for a problem
// that repeats, setup checks, skills and upkeep routines, each read on its own and shown in that order, so
// that nothing on the page moves once it is there. What an act did is said where its card was.

import { actOnFix, dismissSetupChecks, failed, fetchFixes, fetchSetupChecks, type Fix, hiddenLine, painWords, Refused, type SetupCheck } from "./advice-api";
import { SignInRequired } from "./api";
import { busy } from "./busy";
import { button, el } from "./controls";
import { dayText } from "./format";
import { outLink } from "./links";
import { fetchRoutineSuggestions, routineItem } from "./routine-suggest";
import { renderRecommended } from "./skill-recs";
import { fetchRecommendations } from "./skills-api";
import { emptyState, loadingSkeleton, renderFetchError } from "./states";

const INTRO = "What Maku suggests for this repository. Nothing changes until someone presses a button. Maintainers also see setup checks and upkeep routines, and can dismiss a suggestion: that hides it from everyone here for 90 days.";

export function renderSuggestions(host: HTMLElement, repository: string, on: { recommendations?: boolean; skills?: boolean }, get: typeof fetch): void {
  const wait = loadingSkeleton("Loading suggestions");
  host.replaceChildren(el("p", { className: "suggestions-intro", textContent: INTRO }), wait);
  const kind = (fill: (root: HTMLElement) => Promise<void>) => {
    const root = el("section", { className: "suggestions-kind" });
    return { root, filled: fill(root).catch(() => {}) }; // only a sign-in still rejects, and the page is leaving
  };
  const cards = (title: string, unread: string, load: () => Promise<HTMLElement[]>) => kind((root) => fillCards(root, title, unread, load));
  const kinds = [
    ...(on.recommendations ? [
      cards("Problems that repeat", "The repeated problems could not be read.", async () => (await fetchFixes(repository, get)).map((f) => fixCard(f, repository, get))),
      cards("Setup checks", "The setup checks could not be read.", async () => setupCards(await fetchSetupChecks(repository, get), repository, get)),
    ] : []),
    ...(on.skills ? [kind((root) => fillSkills(root, repository, get))] : []),
    ...(on.recommendations ? [
      cards("Upkeep routines", "The upkeep routines could not be read.", async () => (await fetchRoutineSuggestions(get, repository)).map((s) => {
        const card = el("article", { className: "rec-card" });
        card.append(...routineItem(s, get, () => settled(card, hiddenLine)));
        return card;
      })),
    ] : []),
  ];
  void (async () => {
    for (const { root, filled } of kinds) {
      await filled;
      if (root.childElementCount) wait.before(root);
    }
    wait.replaceWith(...(host.querySelector(".suggestions-kind") ? [] : [emptyState({ title: "Nothing to suggest right now",
      body: "Maku suggests something here when three tasks hit the same problem in 30 days, when a check keeps failing, or when a routine would have work." })]));
  })();
}

async function fillCards(root: HTMLElement, title: string, unread: string, load: () => Promise<HTMLElement[]>): Promise<void> {
  try {
    const cards = await load();
    root.replaceChildren(...(cards.length ? [el("h2", { textContent: title }), ...cards] : []));
  } catch (e) {
    if (e instanceof SignInRequired) throw e;
    root.replaceChildren(renderFetchError(unread, () => void fillCards(root, title, unread, load).catch(() => {})));
  }
}

// fillSkills keeps the skills' own cards and acts. An act redraws them, so its answer waits under them and
// takes the focus the pressed button had.
async function fillSkills(root: HTMLElement, repository: string, get: typeof fetch): Promise<void> {
  const notice = el("p", { className: "tab-notice", tabIndex: -1 });
  notice.setAttribute("role", "status");
  const say = (msg: string, tone: "ok" | "bad" | "" = "") => { notice.textContent = msg; notice.dataset.tone = tone; };
  const paint = async (): Promise<void> => {
    const list = renderRecommended(repository, await fetchRecommendations(repository, get), get, say, () => void paint().then(() => notice.focus(), () => {}));
    root.replaceChildren(...(list.childElementCount || notice.textContent ? [list, notice] : []));
  };
  await paint();
}

let ids = 0;

// titled is a card named by its first line, which its buttons point at: several cards repeat them.
function titled(title: string): { card: HTMLElement; act: (label: string, act: string, onClick: (b: HTMLButtonElement) => void) => HTMLButtonElement } {
  const card = el("article", { className: "rec-card" });
  const head = el("p", { className: "rec-suggestion", id: `suggestion-${++ids}`, textContent: title });
  card.append(head);
  return { card, act: (label, act, onClick) => {
    const b = button(label, act, () => onClick(b));
    b.setAttribute("aria-describedby", head.id);
    return b;
  } };
}

const detail = (...kids: (string | Node)[]) => { const p = el("p", { className: "rec-detail" }); p.append(...kids); return p; };
const actions = (...kids: Node[]) => { const box = el("div", { className: "rec-actions" }); box.append(...kids); return box; };

// settled puts what an act did where its card was, and moves the focus there.
function settled(card: HTMLElement, ...what: (string | Node)[]): void {
  const p = el("p", { className: "suggestion-done tab-notice", tabIndex: -1 });
  p.setAttribute("role", "status");
  p.dataset.tone = "ok";
  p.append(...what);
  card.replaceWith(p);
  p.focus();
}

// press runs one act. On success the card gives way to what it did; a failure is said in the card.
async function press(card: HTMLElement, b: HTMLButtonElement, doing: string, work: () => Promise<(string | Node)[]>): Promise<void> {
  card.querySelector(".suggestion-failed")?.remove();
  try {
    settled(card, ...await busy(b, doing, work));
  } catch (e) {
    if (e instanceof SignInRequired) return;
    const p = el("p", { className: "suggestion-failed", textContent: e instanceof Refused ? e.message : failed });
    p.setAttribute("role", "alert");
    card.append(p);
    b.focus();
  }
}

function fixCard(f: Fix, repository: string, get: typeof fetch): HTMLElement {
  const rule = f.kind === "rule";
  const where = f.url ? outLink(rule ? "Pull request" : "Issue", f.url) : "";
  if (f.state !== "open") {
    const { card } = titled(f.title);
    if (f.state === "sent") card.append(detail(`Sent to the maintainers on ${dayText(f.sentAt ?? "")}. `, where));
    else {
      card.append(detail(`${rule ? "Merged" : "Done"} on ${dayText(f.mergedAt ?? "")}. `, where));
      if (f.outcome) card.append(el("p", { className: "suggestion-outcome", textContent: f.outcome }),
        detail("Some drop is normal: Maku suggests a fix when a problem is at its worst."));
    }
    return card;
  }
  const n = f.taskCount ?? 0;
  const { card, act } = titled(`${n} tasks ${painWords[f.pain] ?? "hit the same problem"} in the last 30 days`);
  const text = el("blockquote", { className: "suggestion-text" });
  text.append(el("p", { textContent: f.text }), outLink("Why this helps", f.source));
  card.append(detail(rule ? "Sending it opens a pull request that adds this rule to AGENTS.md:" : "Sending it opens an issue with this advice:"), text,
    detail(`It links ${n > 20 ? "the latest 20 tasks" : `the ${n} tasks`} and names nobody, though a teammate may guess. Only the people who started one of them see this until it is sent.`),
    actions(act("Send to maintainers", "fix-send", (b) => void press(card, b, "Sending…", async () => {
      const got = await actOnFix(repository, f.fixId, "send", get);
      if (got?.status === "already") return ["AGENTS.md already has this rule. Nothing was sent."];
      return ["Sent to the maintainers. ", got?.url ? outLink(got.kind === "rule" ? "Pull request" : "Issue", got.url) : ""];
    }))));
  const send = card.querySelector<HTMLButtonElement>("[data-act=fix-send]")!;
  send.classList.add("primary");
  if (f.canDismiss) send.after(act("Dismiss", "suggestion-hide", (b) => void press(card, b, "Dismissing…", async () => {
    await actOnFix(repository, f.fixId, "dismiss", get);
    return [hiddenLine];
  })));
  return card;
}

// setupCards is one card: the checks are dismissed together.
function setupCards(checks: SetupCheck[], repository: string, get: typeof fetch): HTMLElement[] {
  if (!checks.length) return [];
  const { card, act } = titled("Before the first task, this repository could use:");
  const list = el("ul", { className: "suggestion-checks" });
  for (const c of checks) {
    const li = el("li");
    li.append(el("strong", { textContent: c.title }), ` ${c.detail} `, outLink("How to", c.source));
    list.append(li);
  }
  card.append(list, actions(act("Dismiss", "suggestion-hide", (b) => void press(card, b, "Dismissing…", async () => {
    await dismissSetupChecks(repository, get);
    return [hiddenLine];
  }))));
  return [card];
}
