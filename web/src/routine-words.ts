// SPDX-License-Identifier: Apache-2.0

// What a routine's last check came to, in words. A reason is one of the scheduler's skip reasons
// (internal/factory/intake), or what came of the task it started (RoutineCheck, internal/factory/api).

import { dayAgo } from "./format";
import { externalLink, link } from "./routines";

export interface RoutineCheck {
  at: string;
  reason: string;
  prNumber?: number;
  prURL?: string;
  roomRef?: string;
}

const skipped: Record<string, string> = {
  open_cap: "a pull request is still open",
  cooldown: "waiting after a pull request that was closed or reverted",
  upkeep_budget: "today's upkeep budget is spent",
  breaker_paused: "paused after too many runs that did not merge",
  paused_manual: "a person paused it",
  disabled: "it is disabled",
  kill_switch: "the factory is stopped",
  not_owned: "another factory owns the repository",
  probe_refused: "the findings could not be read safely",
  prompt_invalid: "its instructions were refused",
  skill_missing: "its skill is not on the default branch",
  skill_invalid: "its skill was refused",
  monitor_owns: "the check after a merge is already on it",
};

const came: Record<string, string> = {
  probe_empty: "nothing to do",
  no_op: "nothing to do",
  opened: "opened a pull request",
  started: "started a task",
  escalated: "a person is needed",
  stopped: "the task was stopped",
  rejected: "the task was refused",
};

const has = (t: Record<string, string>, k: string) => Object.hasOwn(t, k);

// checkWords is a reason in a few words; one this page does not know keeps its code, so that it can be
// looked up.
export function checkWords(reason: string): string {
  if (has(came, reason)) return came[reason];
  return `skipped: ${has(skipped, reason) ? skipped[reason] : `a reason this page does not know (${reason})`}`;
}

// lastCheckNode is "Today, nothing to do" or "2 days ago, opened #41". null is a routine that has not
// checked yet; undefined is a factory that does not say.
export function lastCheckNode(c: RoutineCheck | null | undefined): Node {
  const out = document.createDocumentFragment();
  if (c === undefined) out.append("—");
  else if (!c?.at) out.append("No check yet");
  else {
    const pr = c.reason === "opened" ? externalLink(c.prURL, `#${c.prNumber}`) : undefined;
    out.append(dayAgo(c.at), ", ");
    if (pr) out.append("opened ", pr);
    else if (c.roomRef && has(came, c.reason) && c.reason !== "no_op") out.append(link(`/r/${encodeURIComponent(c.roomRef)}`, came[c.reason]));
    else out.append(checkWords(c.reason ?? ""));
  }
  return out;
}
