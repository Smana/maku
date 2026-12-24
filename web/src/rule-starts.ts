// SPDX-License-Identifier: Apache-2.0

// Where an approval rule starts: the decisions a live policy left to a maintainer because of the files
// they touched. Approval memory lists them, so nobody copies a pull request's facts by hand.

import { el } from "./controls";
import { byPullRequest, ruleStart, type RecentDecision } from "./decisions";
import { plural, timeText } from "./format";
import { limiter } from "./limiter";
import { outLink } from "./links";
import { closest, compareRepositories, livePolicies, nextStep, stepNode } from "./policy-progress";
import { read } from "./settings-api";
import { readRecent, type Report } from "./settings";
import { emptyState } from "./states";
import { approvalRuleHref, repoPath } from "./summary";

// Start is one decision a rule can start from.
export interface Start { repository: string; decision: RecentDecision }

export interface Starts {
  starts: Start[]; // newest first
  live: boolean; // a policy is live in one of the repositories read
  nearest?: Report; // the repository whose policy is closest to going live
  unread: number; // the repositories whose policies or decisions could not be read
}

// gatherStarts reads the repositories the reader may read, four at a time, and the decisions of those
// with a live policy: a rule only lets a live policy merge.
export async function gatherStarts(get: typeof fetch): Promise<Starts> {
  const { repositories } = await read<{ repositories: string[] }>("/api/policy/repositories", get);
  const slot = limiter(4);
  const out: Starts = { starts: [], live: false, unread: 0 };
  const reports: Report[] = [];
  await Promise.all(repositories.map((repository) => slot(async () => {
    try {
      const { report } = await read<{ report: Report }>(`/api/policy/repositories/${repoPath(repository)}?summary=1`, get);
      reports.push(report);
      const live = livePolicies(report);
      if (!live.size) return;
      out.live = true;
      const recent = await readRecent(repository, get);
      if (!recent) { out.unread++; return; }
      for (const g of byPullRequest(recent.decisions)) {
        const decision = ruleStart(g, live);
        if (decision) out.starts.push({ repository, decision });
      }
    } catch { out.unread++; }
  })));
  out.starts.sort((a, b) => Date.parse(b.decision.at) - Date.parse(a.decision.at));
  out.nearest = reports.sort(compareRepositories).find((r) => closest(r));
  return out;
}

const link = (href: string, textContent: string, className = "") => el("a", { href, textContent, className });

function startRow(s: Start): HTMLLIElement {
  const li = el("li", { className: "rule-start" });
  const d = s.decision;
  li.append(outLink(`${s.repository} #${d.pullRequest}`, d.commentURL), ` \u00b7 ${d.policy} \u00b7 `, timeText(d.at), " \u00b7 ",
    link(approvalRuleHref(s.repository, d.policy, d.pullRequest), "Create approval rule", "decision-rule-link"));
  return li;
}

const SHOWN = 10;

// startsView is what a new rule can start from; rules is whether one is saved already. Without a live
// policy it says what is missing, and which policy is closest.
export function startsView(s: Starts, rules: boolean): HTMLElement {
  if (!s.live && !s.unread) {
    const r = s.nearest, c = r && closest(r);
    let action: Node | undefined;
    if (r && c) {
      action = el("p", { className: "nearest-policy" });
      (action as HTMLElement).append("Closest to going live: ", link(`/policies/${repoPath(r.repository)}#class-${encodeURIComponent(c.class)}`, `${c.class} on ${r.repository}`),
        ". ", stepNode(nextStep(r, c)));
    }
    return emptyState({ title: "No live policy yet, so nothing can be remembered", body: "An approval rule lets a live policy merge files it would otherwise ask you about.", action });
  }
  const box = el("section", { className: "rule-starts" });
  if (!rules) box.append(el("p", { textContent: "No rule yet. A rule remembers an approval: the next pull request that touches only those files, under the same policy, merges without asking." }));
  box.append(el("h2", { textContent: "Start a rule from a decision" }));
  if (s.starts.length) {
    const ul = el("ul", { className: "rule-start-list" });
    ul.append(...s.starts.slice(0, SHOWN).map(startRow));
    box.append(ul);
    if (s.starts.length > SHOWN) box.append(el("p", { className: "grants-note", textContent: `The newest ${SHOWN} of ${s.starts.length}. Older ones are on each repository's Decisions tab.` }));
  } else {
    box.append(el("p", { textContent: "No merged pull request waited for an approval of its files in the last 30 days. One still open offers its rule in its room." }));
  }
  if (s.unread) box.append(el("p", { className: "grants-note", textContent: `The decisions of ${plural(s.unread, "repository", "repositories")} could not be read.` }));
  return box;
}
