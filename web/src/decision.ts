// SPDX-License-Identifier: Apache-2.0

// An approval's request and its answer as sentences: "The implementer asked for a push",
// "@lea approved a push". The transcript and the ended room's list of runs say them the same way.
// The one text a person wrote, a denial's reason, is returned as text for textContent.

import { ruleFor } from "./approval-help";
import type { RoomEvent } from "./conn";
import { personName, personNodes } from "./person";

const cap = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);
const what = (asked?: RoomEvent) => ruleFor(String(asked?.payload?.class ?? "")).noun;

export function askedText(asked: RoomEvent): string {
  return `The ${asked.actor.role || "agent"} asked for ${what(asked)}`;
}

// decisionText reads d with the request it answers, when the page holds it; without it, "an action".
export function decisionText(d: RoomEvent, asked: RoomEvent | undefined, you?: string, login?: string): string {
  const p = d.payload ?? {};
  const who = cap(personName({ principal: d.actor.id, login }, you));
  const reason = typeof p.reason === "string" && p.reason.trim() ? `: ${p.reason.trim()}` : "";
  switch (p.decision) {
    case "approved": return `${who} approved ${what(asked)}${reason}`;
    case "denied": return `${who} denied ${what(asked)}${reason}`;
    case "expired": return `Nobody decided in time: ${what(asked)}`;
    case "superseded": return `No longer needed: ${what(asked)}`;
  }
  return `${who} decided ${what(asked)}: ${String(p.decision ?? "no answer recorded")}`;
}

// decisionNodes is decisionText with the person as personNodes, so a login the page learns later takes the
// place of a short id. A name that opens the sentence with a capital ("You") is text.
export function decisionNodes(d: RoomEvent, asked: RoomEvent | undefined, you?: string, login?: string): (Node | string)[] {
  const text = decisionText(d, asked, you, login);
  const who = personNodes(d.actor.id, { login, you });
  const name = who[0].textContent!;
  return text.startsWith(`${name} `) ? [...who, text.slice(name.length)] : [text];
}
