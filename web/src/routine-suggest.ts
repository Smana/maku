// SPDX-License-Identifier: Apache-2.0

// One line on /routines: a routine this repository has not set up, and the work it would find now. One at a
// time, the most work first. It is a bonus: when it cannot be read, it is not there.

import { api } from "./api";
import { button, el } from "./controls";
import { outLink } from "./links";
import { repoPath } from "./summary";

export interface RoutineSuggestion { repository: string; routine: string; probeKind: string; count: number; refs?: number[] }

const FOUND: Record<string, (n: number) => string> = {
  "renovate-red": (n) => `${n} Renovate pull requests have failed checks for more than a day.`,
  issues: (n) => `${n} knowledge-gap issues have no entry yet.`,
  "dead-links": (n) => `${n} dead links in the last two link checks.`,
};

export function mountRoutineSuggestion(get: typeof fetch = fetch): HTMLElement {
  const root = el("aside", { className: "routine-suggestion", hidden: true, tabIndex: -1 });
  root.setAttribute("aria-label", "Suggested routine");
  let left: RoutineSuggestion[] = [];
  const paint = () => {
    const s = left[0];
    root.hidden = !s;
    if (!s) return root.replaceChildren();
    const text = el("p");
    text.append(el("strong", { textContent: `${s.repository}:` }), ` ${FOUND[s.probeKind](s.count)} `);
    const kind = s.probeKind === "renovate-red" ? "pull" : "issues";
    const repo = repoPath(s.repository);
    const routine = encodeURIComponent(s.routine);
    for (const n of s.refs ?? []) text.append(outLink(`#${n}`, `https://github.com/${repo}/${kind}/${n}`), " ");
    text.append(`The ${s.routine} routine works on these.`);
    const setUp = el("a", { className: "routine-suggestion-set-up", href: `/routines/${repo}/${routine}/edit?from=catalog`, textContent: "Set it up" });
    const notNow = button("Not now", "suggestion-dismiss", () => void (async () => {
      notNow.disabled = true;
      try {
        const r = await api(`/api/routines/${repo}/${routine}/suggestion/dismiss`, { method: "POST", headers: { "Content-Type": "application/json" }, body: "{}" }, get);
        if (!r.ok) throw new Error();
        left = left.slice(1);
        paint();
        if (!root.hidden) root.focus();
      } catch {
        notNow.disabled = false;
        hint.textContent = "That was not saved. Try again.";
      }
    })());
    const hint = el("span", { className: "hint", textContent: "Not now hides it for everyone on this repository for 90 days." });
    hint.setAttribute("role", "status");
    const acts = el("div", { className: "routine-suggestion-acts" });
    acts.append(setUp, notNow, hint);
    root.replaceChildren(text, acts);
  };
  void (async () => {
    const r = await api("/api/routines/suggestions", {}, get);
    if (!r.ok) return;
    const body = (await r.json()) as { suggestions?: RoutineSuggestion[] };
    left = (body.suggestions ?? []).filter((s) => FOUND[s.probeKind]);
    paint();
  })().catch(() => {});
  return root;
}
