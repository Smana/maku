// SPDX-License-Identifier: Apache-2.0

// What an approval card says around the agent's command: what it wants, why it stopped,
// what each button does, the deadline and whether this viewer may decide. All of it is
// fixed prose chosen by the broker's bounded class code (§6); nothing the agent wrote
// is ever the reason. An unknown code reads as the generic rule.

import { span } from "./duration";
import { absoluteTime, clockTime as clock } from "./format";

// intent is the card's heading: the question the viewer answers. noun is what was asked for, in a
// decision's sentence (decision.ts).
export interface Rule { intent: string; noun: string; why: string; approve: string; deny: string }

const DENIED = "the agent is told no and none of it runs; it may try another way.";

export const RULES: Record<string, Rule> = {
  "forge.push": {
    intent: "Push commits to the forge?",
    noun: "a push",
    why: "The room's policy asks a person before any push to the forge.",
    approve: "the push goes out and the run continues.",
    deny: `nothing is pushed; ${DENIED}`,
  },
  "forge.pr": {
    intent: "Open or change a pull request?",
    noun: "a pull request action",
    why: "The room's policy asks a person before a pull request is opened or changed.",
    approve: "the pull request action goes ahead.",
    deny: `no pull request is touched; ${DENIED}`,
  },
  "forge.other": {
    intent: "Run a command that may write to the forge?",
    noun: "a command that may write to the forge",
    why: "The command is outside the shapes the broker can read as safe (an allowlist): a forge write, an alias or an expansion it cannot see through.",
    approve: "the command runs as written, with the run's forge access.",
    deny: `the command does not run; ${DENIED}`,
  },
  "mcp.write": {
    intent: "Call an MCP tool that can write?",
    noun: "a tool call that can write",
    why: "The tool is not on the run's read-only list, so it may change something outside the room.",
    approve: "the tool call goes ahead.",
    deny: `the tool is not called; ${DENIED}`,
  },
  "shell.high": {
    intent: "Run a command its own harness flagged as high risk?",
    noun: "a command flagged as high risk",
    why: "The harness labelled the command high risk and no other rule matched it.",
    approve: "the command runs as written.",
    deny: `the command does not run; ${DENIED}`,
  },
  "egress.new": {
    intent: "Reach a network destination outside the run's egress allow-lists?",
    noun: "a new network destination",
    why: "The destination is not on the run's egress allow-lists.",
    approve: "the connection is allowed for this call.",
    deny: `no connection is made; ${DENIED}`,
  },
};

const GENERIC: Rule = {
  intent: "Take an action the room's policy gates?",
  noun: "an action",
  why: "The room's policy asks a person before this kind of action.",
  approve: "the action goes ahead.",
  deny: `the action does not run; ${DENIED}`,
};

export const ruleFor = (cls: string): Rule => (Object.hasOwn(RULES, cls) ? RULES[cls] : GENERIC);

export const EXPIRY = "the request expires and the agent is told no";

// deadlineText: "decide by HH:MM (in N min); if nobody decides: …". Another day's deadline
// shows its date. A missing or unreadable expiry says there is none.
export function deadlineText(expiresAt: string, now: number = Date.now()): string {
  const due = new Date(expiresAt);
  if (!expiresAt || isNaN(due.getTime()) || due.getFullYear() < 2000) return "No deadline.";
  const left = due.getTime() - now;
  if (left <= 0) return `The deadline has passed (${clock(due)}); ${EXPIRY}.`;
  const at = due.toDateString() === new Date(now).toDateString() ? clock(due) : absoluteTime(expiresAt, now);
  return `Decide by ${at} (in ${span(left)}); if nobody decides: ${EXPIRY}.`;
}

// expiredAt: the deadline's local HH:MM once `now` is at or past it; undefined before, or with no
// readable deadline. The one test the card, its status and the count share.
export function expiredAt(expiresAt: string | undefined, now: number = Date.now()): string | undefined {
  const due = new Date(expiresAt ?? "");
  if (!expiresAt || isNaN(due.getTime()) || due.getFullYear() < 2000 || due.getTime() > now) return undefined;
  return clock(due);
}

export const expiredText = (hhmm: string) => `No one decided by ${hhmm}, so the agent was told no. It can ask again.`;

export interface Standing {
  principal: string; role: string; approver: boolean;
}

// decideStatus says whether the viewer may decide this approval, and why not. The broker
// still enforces it (four-eyes, who decided first); this only explains. prompters absent
// (an older broker) never hides the buttons.
export function decideStatus(o: { you?: Standing; sealed?: boolean; fourEyes?: boolean; prompters?: string[]; expiresAt?: string; now?: number }): { can: boolean; text: string } {
  const y = o.you;
  if (o.sealed) return { can: false, text: "This room is sealed: nothing here can be decided." };
  const late = expiredAt(o.expiresAt, o.now);
  if (late) return { can: false, text: expiredText(late) };
  if (!y || !(y.approver || y.role === "owner")) return { can: false, text: "Waiting for an approver: only approvers decide, and you are not one in this room." };
  if (o.fourEyes && o.prompters?.includes(y.principal)) {
    return { can: false, text: "Waiting for another approver: you prompted this turn (four-eyes)." };
  }
  return { can: true, text: "You can decide." };
}
