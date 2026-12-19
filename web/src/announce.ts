// SPDX-License-Identifier: Apache-2.0

// The transcript's voice for a screen reader. The transcript is a role="log" whose own live
// announcing is off (room.ts): left on, every tool row, fold and plumbing line would be read out.
// This region says only what a person would want read aloud as it arrives, the agents' prose and
// other people's messages, politely and at most once every ANNOUNCE_GAP_MS, the latest one wins.
// The Now band already announces the room's status (strip.ts); nothing here repeats it.

import { actorName, boring, briefKind } from "./chat";
import type { RoomEvent } from "./conn";

export const ANNOUNCE_GAP_MS = 2000;
const MAX_CHARS = 160;

// spoken is what the region would say for e, or "" for what it never says: anything but a message,
// a system actor's line (the factory's narration, the skills pin), boilerplate, a run's brief and the
// viewer's own message. The text is plain: no Markdown marks, one line, cut at MAX_CHARS.
export function spoken(e: RoomEvent, you?: string): string {
  if (e.type !== "message" || (e.actor.kind !== "agent" && e.actor.kind !== "human")) return "";
  if (e.actor.id === you || boring(e) || briefKind(e)) return "";
  const p = e.payload ?? {};
  if (p.kind === "skills_pinned" || p.kind === "skill_loaded" || p.kind === "task_state" || p.kind === "team_comment") return "";
  let text = String(p.text ?? "").replace(/[`*]/g, "").replace(/^\s*[#>]+\s*/gm, "").replace(/\s+/g, " ").trim();
  if (!text) return "";
  if (text.length > MAX_CHARS) text = `${text.slice(0, MAX_CHARS - 1).trimEnd()}…`;
  const who = e.actor.kind === "agent" ? e.actor.role || "the agent" : actorName(e.actor, you);
  return `${who}: ${text}`;
}

export interface Announcer {
  el: HTMLElement;
  offer(e: RoomEvent, you?: string): void;
  dispose(): void;
}

// mountAnnouncer is the region: the first message is said at once, the ones after it within the gap
// are coalesced into the latest, said when the gap ends.
export function mountAnnouncer(now: () => number = Date.now): Announcer {
  const el = document.createElement("div");
  el.className = "transcript-live sr-only";
  el.setAttribute("aria-live", "polite");
  el.setAttribute("aria-atomic", "true");
  let last = -Infinity;
  let waiting = "";
  let timer: ReturnType<typeof setTimeout> | undefined;
  const say = (text: string) => {
    el.textContent = text;
    last = now();
  };
  return {
    el,
    offer(e, you) {
      const text = spoken(e, you);
      if (!text) return;
      const wait = last + ANNOUNCE_GAP_MS - now();
      if (wait <= 0 && timer === undefined) { say(text); return; }
      waiting = text;
      timer ??= setTimeout(() => { timer = undefined; say(waiting); }, Math.max(0, wait));
    },
    dispose() { clearTimeout(timer); timer = undefined; },
  };
}

// transcriptLog makes chat the transcript's log, named by its heading, its own announcing off, and
// puts the announcer beside the heading. room.ts and the offline preview call it the same way.
export function transcriptLog(chat: HTMLElement, heading: HTMLElement, now?: () => number): Announcer {
  chat.setAttribute("role", "log");
  chat.setAttribute("aria-live", "off"); // a log is polite by default: every tool row would be read
  chat.setAttribute("aria-labelledby", heading.id);
  const a = mountAnnouncer(now);
  heading.after(a.el);
  return a;
}
