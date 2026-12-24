// SPDX-License-Identifier: Apache-2.0

// Why a policy cannot be promoted yet, one line per blocker the evidence names, each with its next
// step (correctness signals W6). The words are internal/factory/meaning's Blocker, said the same way.

import { commandText } from "./commands";
import { reasonText } from "./reasons";
import { plural } from "./format";
import type { Evidence } from "./settings";

// unknown marks a code these words do not know: says is then the code with spaces.
export interface BlockerLine { code: string; says: string; next?: string; unknown?: true }

// The rules of the second plan the words may name: off until the factory enforces them.
// repository and policy are what its commands name.
export interface BlockerRules { uncheckedStaysShadow?: boolean; wrongLabel?: boolean; adopted?: boolean; repository?: string; policy?: string }


// sinceWords is the count toward the minimum, and the wrong call that restarted it.
export function sinceWords(e: Pick<Evidence, "clean" | "minimum" | "wrong">): string {
  return `${e.clean} of ${e.minimum} agreed${e.wrong ? ` since the wrong call on #${e.wrong.pullRequest}` : ""}`;
}

// Without the evidence (e undefined), a blocker that counts is said with no count: a made-up one
// would be wrong.
export function blockerLine(code: string, e: Pick<Evidence, "clean" | "minimum" | "bad" | "wrong" | "unread" | "refusal"> | undefined, rules: BlockerRules = {}): BlockerLine {
  switch (code) {
    case "below_minimum":
      return { code, says: e ? `Needs ${plural(Math.max(1, e.minimum - e.clean), "more decision", "more decisions")} you agree with${e.wrong ? `: ${sinceWords(e)}` : ""}.` : "Needs more decisions you agree with.",
        next: "Merge unchanged the pull requests it would have merged." };
    case "bad_outcome":
      return { code, says: e ? `${plural(Math.max(1, e.bad), "wrong call", "wrong calls")} among its recent merges.` : "Wrong calls among its recent merges.",
        next: "The count restarted after the last one: promote again once enough decisions agree." };
    case "no_drill":
    case "drill_not_passed":
      return { code, says: "No rollback drill on this repository yet.",
        next: `Run \`maku policy drill ${rules.repository ?? "owner/name"}#PR\` on a merged pull request, with its number for PR, then merge the revert it opens.` };
    case "history_unread":
      return { code, says: `Maku cannot read who changed ${e?.unread?.length ? e.unread.map((n) => `#${n}`).join(", ") : "a pull request"}, or what it said when it merged: it may hide a wrong call.`,
        next: "As a maintainer, edit its text on GitHub and save it. One with more than 100 label changes, or 2,000 comments, blocks until 180 days after its merge. If Maku's question on it is gone, it blocks until 180 days after its merge, unless you label it `factory/wrong`." };
    case "live_refused":
      return e?.refusal ? { code, says: `The factory would refuse it live: ${e.refusal}.` }
        : { code, says: "The factory would refuse it live.", next: `Read why with \`maku policy explain${rules.repository && rules.policy ? ` ${rules.repository} ${rules.policy}` : ""}\`.` };
    case "Unchecked":
      if (rules.uncheckedStaysShadow) return { code, says: "Nothing checks what these changes mean, so this policy cannot merge alone.",
        next: rules.adopted ? "Add a shape." : "Add a signal: require a plan and tests, or a shape." };
      break;
    case "candidates_open":
      if (rules.wrongLabel) return { code, says: "Later fixes may have corrected a merge of this policy. Answer them first.", next: "Answer each candidate." };
      break;
  }
  return { code, says: `${reasonText(code)}.`, unknown: true };
}

export function blockerLines(e: Evidence, rules: BlockerRules = {}): BlockerLine[] {
  return (e.blockers ?? []).map((code) => blockerLine(code, e, rules));
}

// blockerList is the lines as a list, each next step after its blocker.
export function blockerList(lines: BlockerLine[]): HTMLUListElement {
  const ul = document.createElement("ul");
  ul.className = "promote-blockers";
  for (const l of lines) {
    const li = document.createElement("li");
    li.dataset.code = l.code;
    const says = document.createElement("span");
    says.className = "blocker-says";
    says.textContent = l.says;
    li.append(says);
    if (l.next) {
      li.append(" ", commandText(l.next, "blocker-next", "span"));
    }
    ul.append(li);
  }
  return ul;
}
