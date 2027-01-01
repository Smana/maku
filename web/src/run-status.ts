// SPDX-License-Identifier: Apache-2.0

// The run status is the first thing a room says: where it stands, in an icon, a colour and words.
// It mirrors internal/summary/runstatus.go, and web/test/run-status.test.ts runs the cases the Go
// side runs (internal/summary/testdata/runstatus.json). The words are fixed phrases, numbers and a
// role the page bounds: text an agent wrote never enters the line.

import { span } from "./duration";
export type StatusKind = "running" | "queued" | "waiting-you" | "waiting-other" | "waiting-pr" | "waiting"
  | "done" | "failed" | "stopped";

export interface RunStatus { kind: StatusKind | ""; icon: string; words: string }

export interface StatusIn {
  state?: string; phase?: string;
  reasonCode?: string; // the factory's raw code (the summary's reasonCode), never the prose reason
  runRole?: string; runStartedAt?: string; runPresent?: boolean;
  pr?: number; issue?: number;
  mergedByHand?: boolean; // a person merged the pull request, not Maku and not another App
  waitsFor?: { issue: number; why: string }; // the issue the task waits for or asks about, and what became of it
  mine?: number; others?: number; // live approvals the viewer may decide, and those only others may
  step?: { kind: string; label?: string; approve?: boolean } | null; // approve: an approval settles the PR
  now?: number; // ms since the epoch
}

// FAILURES is why a task failed, in words, by the factory's reason code.
const FAILURES: Record<string, string> = {
  "budget-task": "too little task budget left for a run", resume_budget: "too little task budget left to resume", ci_red: "CI stayed red",
  ci_cancelled: "a check was cancelled", deadline: "time limit reached", agent_error: "the agent stopped on an error",
  agent_stuck: "the agent was stuck", stuck: "no activity", stalled: "no progress",
  not_met: "the acceptance checks are unmet", judge_impossible: "cannot be done as asked", pod_lost: "the sandbox was lost",
  run_unschedulable: "no capacity for the run", secret_scan_red: "the secret scan failed",
  review_rounds_exhausted: "the review did not settle", no_verdict: "no review verdict",
};

// The stops the status line names (#644), as internal/summary/runstatus.go's stopWords.
const STOPS: Record<string, string> = { cancelled: "cancelled", discarded: "discarded", issue_deleted: "issue deleted" };

const ROLE = /^[a-z][a-z0-9-]{0,23}$/;

// lostWords is what became of the issue a task asks about, "" for one that is open: internal/summary/waiting.go's LostWords.
export function lostWords(w?: { issue: number; why: string }): string {
  if (w?.why === "missing") return `Maku can't find #${w.issue} any more`;
  return w?.why === "dropped" || w?.why === "reverted" ? `#${w.issue} was ${w.why}` : "";
}

export function statusLine(i: StatusIn): RunStatus {
  const s = (kind: StatusKind, icon: string, words: string): RunStatus => ({ kind, icon, words });
  const fail = (): RunStatus => {
    const w = (i.reasonCode && Object.hasOwn(FAILURES, i.reasonCode) ? FAILURES[i.reasonCode] : "")
      || (i.phase === "Rejected" ? "rejected" : i.phase === "Reverted" ? "the merge was reverted" : "");
    return s("failed", "✗", w ? `Failed — ${w}` : "Failed");
  };
  const mine = i.mine ?? 0, others = i.others ?? 0, pr = i.pr ?? 0, issue = i.issue ?? 0;
  if (i.state === "done") return s("done", "✓", i.phase === "NoOp" ? "Done — nothing to change" : pr > 0 ? (i.mergedByHand ? "Done — merged by hand" : "Done — merged") : "Done");
  if (i.state === "failed") return fail();
  if (i.state === "stopped" || i.phase === "Closed" || i.phase === "Sealed") {
    const w = i.reasonCode && Object.hasOwn(STOPS, i.reasonCode) ? STOPS[i.reasonCode] : ""; // #644
    return s("stopped", "■", w ? `Stopped — ${w}` : "Stopped");
  }
  if (mine === 1) return s("waiting-you", "⏳", "Waiting for you — approve a pending action");
  if (mine > 1) return s("waiting-you", "⏳", `Waiting for you — decide ${mine} approvals`);
  if (others > 0) return s("waiting-other", "⏳", "Waiting for another approver");
  if (i.step?.kind === "pr" && pr > 0 && i.step.approve) return s("waiting-pr", "⏳", `Waiting — review and approve PR #${pr}`);
  if (i.step?.kind === "pr" && pr > 0) return s("waiting-pr", "⏳", `Waiting — review and merge PR #${pr}`);
  if (i.step?.kind === "answer" && issue > 0) return s("waiting", "⏳", `Waiting — answer the question on issue #${issue}`);
  if (i.phase === "Escalated") {
    const w = lostWords(i.waitsFor) || (i.reasonCode && Object.hasOwn(FAILURES, i.reasonCode) ? FAILURES[i.reasonCode] : "");
    return s("waiting", "⏳", w ? `Escalated — ${w}` : "Escalated — a maintainer decides");
  }
  if (i.phase === "AwaitingHuman") return s("waiting", "⏳", "Waiting on a maintainer");
  if (i.state === "waiting_for_human") return s("waiting", "⏳", "Waiting — for the next message or run");
  if (i.phase === "Triaged" && i.waitsFor) return s("waiting", "⏳", `Waits for #${i.waitsFor.issue}${i.waitsFor.why === "reverted" ? ": its change was reverted" : ""}`);
  if (i.state === "queued") return s("queued", "○", "Queued");
  if (i.state === "running") {
    if (i.runPresent) {
      const t = i.runStartedAt ? Date.parse(i.runStartedAt) : NaN;
      const parts = [i.runRole && ROLE.test(i.runRole) ? i.runRole : "", isNaN(t) ? "" : span((i.now ?? Date.now()) - t)].filter(Boolean);
      return s("running", "●", parts.length ? `Running — ${parts.join(", ")}` : "Running");
    }
    // The headline is the task's state, never the last run's.
    if (pr > 0 && i.phase === "Reviewing") return s("running", "●", `Reviewing — PR #${pr} handed to the reviewer`);
    if (i.phase === "AwaitingCI") return s("waiting", "⏳", pr > 0 ? `Waiting on CI — PR #${pr}` : "Waiting on CI");
    return s("running", "●", "Running — between runs");
  }
  return { kind: "", icon: "", words: "" };
}
