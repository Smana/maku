// SPDX-License-Identifier: Apache-2.0

// A routine a repository has not set up, and the work it would find now: one line at a time on /routines,
// the most work first, and the repository's own on its Suggestions tab.

import { failed, hiddenLine } from "./advice-api";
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

// fetchRoutineSuggestions reads repository's suggestions, or every repository's; none when the install has
// no routines.
export async function fetchRoutineSuggestions(get: typeof fetch, repository = ""): Promise<RoutineSuggestion[]> {
  const r = await api(`/api/routines/suggestions${repository && `?${new URLSearchParams({ repository })}`}`, {}, get);
  if (r.status === 404) return [];
  if (!r.ok) throw new Error(`Routine suggestions are unavailable (${r.status}).`);
  const body = (await r.json()) as { suggestions?: RoutineSuggestion[] };
  return (body.suggestions ?? []).filter((s) => FOUND[s.probeKind]);
}

// routineItem is s's words, the work it found and its two acts; gone runs once "Not now" is saved. named
// starts with the repository, for a page that is not its own.
export function routineItem(s: RoutineSuggestion, get: typeof fetch, gone: () => void, named = false): HTMLElement[] {
  const found = FOUND[s.probeKind](s.count);
  const text = el("p");
  text.append(el("strong", { textContent: named ? `${s.repository}:` : found }), named ? ` ${found}` : "", ` The ${s.routine} routine works on these.`);
  const repo = repoPath(s.repository);
  const routine = encodeURIComponent(s.routine);
  const refs = el("ul", { className: "rec-evidence" });
  for (const n of s.refs ?? []) {
    const li = el("li");
    li.append(outLink(`#${n}`, `https://github.com/${repo}/${s.probeKind === "renovate-red" ? "pull" : "issues"}/${n}`));
    refs.append(li);
  }
  const setUp = el("a", { className: "primary", href: `/routines/${repo}/${routine}/edit?from=catalog`, textContent: "Set it up" });
  const hint = el("span", { className: "hint", textContent: "Not now hides it from everyone on this repository for 90 days." });
  hint.setAttribute("role", "status");
  const notNow = button("Not now", "suggestion-dismiss", () => void (async () => {
    notNow.disabled = true;
    try {
      const r = await api(`/api/routines/${repo}/${routine}/suggestion/dismiss`, { method: "POST", headers: { "Content-Type": "application/json" }, body: "{}" }, get);
      if (!r.ok) throw new Error();
      gone();
    } catch {
      notNow.disabled = false;
      hint.textContent = failed;
      notNow.focus();
    }
  })());
  const acts = el("div", { className: "rec-actions" });
  acts.append(setUp, notNow, hint);
  return [text, refs, acts];
}

// mountRoutineSuggestion is the line on /routines. It is a bonus: when it cannot be read, it is not there.
export function mountRoutineSuggestion(get: typeof fetch = fetch): HTMLElement {
  const root = el("aside", { className: "routine-suggestion", hidden: true, tabIndex: -1 });
  root.setAttribute("aria-label", "Suggested routine");
  let left: RoutineSuggestion[] = [];
  const paint = () => {
    root.hidden = !left.length;
    root.replaceChildren(...(left.length ? routineItem(left[0], get, () => {
      left = left.slice(1);
      if (left.length) {
        paint();
        root.focus();
        return;
      }
      // Keep an accessible status message after dismissing the last item rather than dropping focus.
      const done = el("p", { className: "hint", tabIndex: -1, textContent: hiddenLine });
      done.setAttribute("role", "status");
      root.hidden = false;
      root.replaceChildren(done);
      done.focus();
    }, true) : []));
  };
  void fetchRoutineSuggestions(get).then((found) => { left = found; paint(); }).catch(() => {});
  return root;
}
