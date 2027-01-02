// SPDX-License-Identifier: Apache-2.0

// What came of a room whose run has ended: the result, why it stopped, the pull request, its checks
// and the cost, from summary/v1 alone. A fact the broker does not hold is left out, never guessed.
// The one text an agent wrote, its hand-off, is labelled as its own report and set as text.

import { el } from "./controls";
import { span } from "./duration";
import { isLive, personaLabel, terminal } from "./flow";
import { plural, timeText } from "./format";
import { outLink } from "./links";
import { personName } from "./person";
import { reasonText } from "./reasons";
import { fmtTokens } from "./strip";
import { inlineCode, spendWords, type Evidence, type FlowNode, type Summary } from "./summary";

const nodesOf = (s: Summary): FlowNode[] => s.flow?.nodes ?? [];

// isEnded: no run is on, and nothing more comes until a person acts. Between two runs, on CI or in
// the queue the factory still works. A room that waits before its first run has no outcome yet, and
// neither has one whose task asks about an issue it needs.
export function isEnded(s: Summary): boolean {
  const st = s.status;
  if (st.waitsFor) return false;
  if ((st.run && !st.run.endedAt) || nodesOf(s).some(isLive)) return false;
  if (terminal.has(st.phase)) return true;
  return nodesOf(s).length > 0 && st.state !== "running" && st.state !== "queued";
}

const mergedPhase = (p: string) => p === "Merged" || p === "Verifying" || p === "Done";

// mergeWords says Maku merged only on mergedHow, which the factory sets for its own merges alone. Any
// other App ("<slug>[bot]": Renovate, a merge queue) goes by its name, a person by their login.
function mergeWords(st: Summary["status"]): string {
  const by = st.pr?.mergedBy;
  if (!by) return "Merged";
  const how = st.policy?.mergedHow;
  if (how) return how === "approved" ? "Merged by Maku, after a maintainer's approval" : "Merged by Maku, under its policy";
  return `Merged by ${by.endsWith("[bot]") ? by.slice(0, -"[bot]".length) : personName({ login: by })}`;
}

// taskPhase is the phase the task ended in. A closed or sealed room's own phase hides it; the last
// milestone that ended the task still says it.
function taskPhase(s: Summary): string {
  const p = s.status.phase;
  if (p !== "Closed" && p !== "Sealed") return p;
  return s.flow?.milestones?.filter((m) => terminal.has(m.phase) && m.phase !== "Closed" && m.phase !== "Sealed").at(-1)?.phase ?? p;
}

function result(s: Summary): (string | Node)[] {
  const st = s.status;
  const runs = nodesOf(s);
  const phase = taskPhase(s);
  switch (phase) {
    case "Done": case "Merged": {
      if (!st.pr) {
        if (st.reasonCode === "proposal_filed") return ["Proposal filed"];
        if (st.reasonCode === "proposal_ready") return ["Proposal ready"];
        return ["Finished"];
      }
      const at = s.flow?.milestones?.find((m) => mergedPhase(m.phase))?.at;
      return at ? [`${mergeWords(st)} · `, timeText(at)] : [mergeWords(st)];
    }
    case "Reverted": return ["Merged, then reverted"];
    case "NoOp": return ["Finished: nothing to change"];
    case "Rejected": return ["Rejected"];
    case "Escalated": case "Stopped": case "Closed": case "Sealed": {
      const verb = st.reasonCode === "cancelled" ? "Cancelled" : phase === "Closed" || phase === "Sealed" ? "Closed" : "Stopped";
      return [!runs.length ? `${verb} before any run started` : st.pr ? `${verb} after opening its pull request` : `${verb} before opening a pull request`];
    }
  }
  if (st.pr) return ["Pull request ready for a maintainer"];
  const last = runs[runs.length - 1]?.outcome;
  return [last === "succeeded" ? "The last run finished" : last === "failed" || last === "lost" ? "The last run failed" : last ? "The last run was stopped" : "The last run ended"];
}

const cap = (t: string) => t.charAt(0).toUpperCase() + t.slice(1);

function why(s: Summary): string {
  const st = s.status;
  if (st.state === "done") return "";
  if (!["Escalated", "Stopped", "Rejected", "Reverted", "Closed"].includes(taskPhase(s))) return "";
  const text = st.reason || (st.reasonCode && st.reasonCode !== "cancelled" ? reasonText(st.reasonCode) : "");
  if (!text) return "";
  const b = st.budget;
  const over = b && b.limitTokens > 0 && b.usedTokens > b.limitTokens;
  return cap(text) + (over ? `: ${fmtTokens(b.usedTokens)} tokens used, limit ${fmtTokens(b.limitTokens)}` : "");
}

const RESULTS: [string, string][] = [["pass", "passed"], ["fail", "failed"], ["timeout", "timed out"], ["skip", "skipped"]];

function checks(ev?: Evidence): string {
  const head = ev?.head ? `, on ${ev.head.slice(0, 7)}` : "";
  if (!ev?.checks) return ev?.stale ? "None for the latest commit" : "";
  if (ev.checks.skipped) return `Skipped: ${ev.checks.skipped}${head}`;
  const parts = RESULTS.map(([k, words]) => [ev.checks!.steps?.filter((x) => x.result === k).length ?? 0, words] as const)
    .filter(([n]) => n > 0).map(([n, words]) => `${n} ${words}`);
  return parts.length ? parts.join(", ") + head : "";
}

function cost(s: Summary): string {
  const runs = nodesOf(s);
  const ms = runs.reduce((t, n) => t + Math.max(0, Date.parse(n.endedAt ?? "") - Date.parse(n.startedAt ?? "") || 0), 0);
  const work = runs.length ? `${plural(runs.length, "run")}${ms > 0 ? `, ${span(ms)}` : ""}` : "";
  return [cap(spendWords(s.status)), work].filter(Boolean).join(" · ");
}

let ids = 0;

// renderOutcome fills root, a region named by its heading. It rebuilds only when a fact changed: a
// rebuild would drop the focus from its link.
export function renderOutcome(root: HTMLElement, s: Summary): void {
  const st = s.status;
  const report = [...nodesOf(s)].reverse().find((n) => n.handoff);
  const key = JSON.stringify([st.phase, st.reason, st.reasonCode, st.pr, st.issue, st.policy?.mergedHow, st.evidence, st.budget, st.spend, st.spendFinal, st.state,
    s.flow?.milestones, nodesOf(s)]);
  if (root.dataset.key === key) return;
  root.dataset.key = key;
  root.classList.add("outcome");
  const title = el("h2", { id: root.getAttribute("aria-labelledby") || `outcome-title-${++ids}`, textContent: "Outcome" });
  root.setAttribute("aria-labelledby", title.id);
  const dl = el("dl");
  const fact = (name: string, value: (string | Node)[]) => {
    if (!value.some((v) => typeof v !== "string" || v)) return;
    const dd = el("dd");
    dd.append(...value);
    dl.append(el("dt", { textContent: name }), dd);
  };
  fact("Result", result(s));
  fact("Why it stopped", [why(s)]);
  if (st.pr) fact("Pull request", [outLink(`#${st.pr.number}`, st.pr.url)]);
  if ((st.reasonCode === "proposal_filed" || st.reasonCode === "proposal_ready") && st.issue?.url) {
    fact("Proposal", [outLink(`#${st.issue.number}`, st.issue.url)]);
  }
  fact("Checks", [checks(st.evidence)]);
  fact("Cost", [cost(s)]);
  if (report) fact(`The ${personaLabel(report.persona || report.role)} reports`, inlineCode(report.handoff!));
  root.replaceChildren(title, dl);
}
