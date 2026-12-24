// SPDX-License-Identifier: Apache-2.0

import { plural } from "./format";
import { outLink } from "./links";
import { reasonText } from "./reasons";
import { timeText } from "./settings-api";
import { approvalRuleHref, repoPath } from "./summary";

export interface DecisionRows {
  counted: boolean; files: number; maxFiles: number; lines: number; maxLines: number;
  shape?: string; holdout?: string; oracle?: string; age?: string; reviewer?: string;
}
export interface RecentDecision {
  at: string; pullRequest: number; head: string; outcome: string; policy: string; reason: string;
  rows: DecisionRows; considered?: string; resolved?: string; commentURL: string;
}
export interface Recent { repository: string; since: string; decisions: RecentDecision[] }
export interface DecisionCounts { automatic: number; afterApproval: number }

function el<K extends keyof HTMLElementTagNameMap>(tag: K, text?: string, cls?: string): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (text !== undefined) e.textContent = text;
  if (cls) e.className = cls;
  return e;
}

const merged = (d: RecentDecision): boolean => ["arm", "auto", "merge", "merged"].includes(d.outcome);
// approved: a maintainer's approval made the merge, so it says nothing of what the policy does alone.
const approved = (d: RecentDecision): boolean => ["maintainer_approved", "reentered_approved"].includes(d.reason);

export function outcomeWords(d: RecentDecision): string {
  if (merged(d)) return approved(d) ? "Merged after approval" : "Merged on its own";
  if (d.outcome === "shadow" && d.reason === "shadow_would_arm") return "Would merge";
  if (d.outcome === "shadow") return "Shadow decision";
  return "Waited for a maintainer";
}

function measurement(d: RecentDecision, limits: boolean): string[] {
  if (!d.rows.counted) return [];
  const out: string[] = [];
  if (limits && d.rows.maxLines > 0) out.push(`${plural(d.rows.lines, "line")} changed, limit ${d.rows.maxLines}`);
  if (limits && d.rows.maxFiles > 0) out.push(`${plural(d.rows.files, "file")} changed, limit ${d.rows.maxFiles}`);
  if (out.length === 0) out.push(`${plural(d.rows.files, "file")} and ${plural(d.rows.lines, "line")} changed`);
  return out;
}

export function decisionCriterion(d: RecentDecision): string {
  const measured = measurement(d, d.reason === "patch_too_large");
  const words = d.reason === "clean" || d.reason === "armed" ? "" : reasonText(d.reason);
  const main = d.reason === "patch_too_large" && measured.length ? measured.join("; ") : [...measured, words].filter(Boolean).join("; ");
  if (d.reason !== "no_policy_matched" || !d.considered) return main;
  const considered = d.considered.split(",").filter(Boolean).map((entry) => {
    const [policy, reason] = entry.split(":", 2);
    return `${policy}: ${reasonText(reason ?? "")}`;
  });
  return [main, ...considered].join("; ");
}

// ruleOffered is whether a decision may lead to an approval rule: a rule lets a live policy merge what it
// held for its files alone, so the policy has a name ("-" is the record of none) and is live now, and the decision still
// stands. The decisions carry no open or merged state, so "stands" is the pull request's latest.
export function ruleOffered(d: { policy: string; outcome: string; reason: string }, latest: boolean, live: ReadonlySet<string>): boolean {
  return latest && d.outcome === "human" && d.reason === "approval_required" && d.policy !== "" && d.policy !== "-" && live.has(d.policy);
}

// weight settles two decisions of the same moment, several policies answering one pull request: what
// merged it says more than who waited, and that more than what a shadow policy would have done.
const weight = (d: RecentDecision): number => merged(d) ? 3 : d.outcome === "human" ? 2 : d.reason === "shadow_would_arm" ? 1 : 0;

// PullRequestDecisions is a pull request's outcome, its latest decision, and the others behind it.
export interface PullRequestDecisions { latest: RecentDecision; others: RecentDecision[] }

// byPullRequest groups the decisions, each pull request once, the one decided last first.
export function byPullRequest(decisions: RecentDecision[]): PullRequestDecisions[] {
  const time = (d: RecentDecision) => Date.parse(d.at);
  const groups = new Map<number, RecentDecision[]>();
  for (const d of decisions) groups.set(d.pullRequest, [...(groups.get(d.pullRequest) ?? []), d]);
  return [...groups.values()].map((all) => {
    const [latest, ...others] = all.sort((a, b) => time(b) - time(a) || weight(b) - weight(a));
    return { latest, others };
  }).sort((a, b) => time(b.latest) - time(a.latest));
}

// ruleStart is the decision of a pull request that a rule can start from: one that waited for an approval
// of its files under a policy live now, still its latest or approved since.
export function ruleStart(g: PullRequestDecisions, live: ReadonlySet<string>): RecentDecision | undefined {
  const d = [g.latest, ...g.others].find((x) => ruleOffered(x, true, live));
  return d && (d === g.latest || approved(g.latest)) ? d : undefined;
}

const PAGE = 10;
const HEADINGS = ["Pull request", "Outcome", "Policy", "Deciding criterion", "When"];

function link(href: string, text: string, cls?: string): HTMLAnchorElement {
  const a = el("a", text, cls);
  a.href = href;
  return a;
}

// policyName links a decision's policy to its row; "-" is the record of none.
function policyName(repository: string, policy: string): string | Node {
  if (!policy || policy === "-") return "none";
  return repository ? link(`/policies/${repoPath(repository)}#class-${encodeURIComponent(policy)}`, policy) : policy;
}

// othersFold is the pull request's other decisions, and the way to everything recorded about it.
function othersFold(g: PullRequestDecisions, repository: string, now: number): HTMLElement {
  const fold = el("details", undefined, "decision-others");
  const ul = el("ul");
  for (const d of g.others) {
    const li = el("li");
    const why = decisionCriterion(d);
    li.append(`${outcomeWords(d)}, `, policyName(repository, d.policy), ", ", timeText(d.at, now), why ? `: ${why}` : "");
    ul.append(li);
  }
  fold.append(el("summary", plural(g.others.length, "other decision")), ul);
  if (repository) fold.append(link(`/policies/${repoPath(repository)}/decisions/${g.latest.pullRequest}`, "Everything recorded"));
  return fold;
}

// recentDecisions is one row per pull request, ten at a time. live names the policies that are live now,
// as the repository's report says.
export function recentDecisions(recent: Recent, now: number = Date.now(), live: ReadonlySet<string> = new Set()): HTMLElement {
  const box = el("div");
  const table = el("table", undefined, "rooms settings-table decisions-table");
  const head = el("tr");
  for (const label of HEADINGS) {
    const th = el("th", label);
    th.scope = "col";
    head.append(th);
  }
  table.append(el("thead"), el("tbody"));
  table.tHead!.append(head);
  const rows = byPullRequest(recent.decisions).map((g) => {
    const d = g.latest;
    const why = el("div", undefined, "decision-why");
    const criterion = decisionCriterion(d);
    if (criterion) why.append(el("span", criterion));
    if (recent.repository && ruleOffered(d, true, live)) {
      if (criterion) why.append(" \u00b7 ");
      why.append(link(approvalRuleHref(recent.repository, d.policy, d.pullRequest), "Create approval rule", "decision-rule-link"));
    }
    if (g.others.length) why.append(othersFold(g, recent.repository, now));
    const row = el("tr");
    for (const [i, value] of [outLink(`#${d.pullRequest}`, d.commentURL), outcomeWords(d), policyName(recent.repository, d.policy), why, timeText(d.at, now)].entries()) {
      const cell = el("td");
      cell.dataset.label = HEADINGS[i];
      cell.append(value);
      row.append(cell);
    }
    return row;
  });
  box.append(table);
  const more = el("button", undefined, "decisions-more");
  more.type = "button";
  const show = () => {
    const next = rows.splice(0, PAGE);
    table.tBodies[0].append(...next);
    more.textContent = `Show ${Math.min(PAGE, rows.length)} more of ${rows.length}`;
    if (!rows.length) more.remove();
    return next[0];
  };
  show();
  // The keyboard goes to the first row that appeared, not to a button that may be gone.
  more.onclick = () => show()?.querySelector("a")?.focus();
  if (rows.length) box.append(more);
  return box;
}

// decisionCounts is how many pull requests Maku merged on its own, and how many after a maintainer
// approved, each pull request once.
export function decisionCounts(recent: Recent): DecisionCounts {
  const alone = new Map<number, boolean>();
  for (const d of recent.decisions) if (merged(d)) alone.set(d.pullRequest, (alone.get(d.pullRequest) ?? true) && !approved(d));
  const automatic = [...alone.values()].filter(Boolean).length;
  return { automatic, afterApproval: alone.size - automatic };
}
