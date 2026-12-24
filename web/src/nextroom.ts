// SPDX-License-Identifier: Apache-2.0

// After an act in a room, the way to the next one that waits for the reader: one line under the cards.
// It is read again at each act, and stays away while no other room waits or the list cannot be read.

import type { NeedItem, NeedsPage } from "./api";
import { el } from "./controls";
import { icon } from "./icons";
import { cardLink } from "./rooms-list";

// The acts that answer something the room waited for. A message, a stop or a run started answers nothing.
const ANSWERS = new Set(["decide", "answer", "plan", "retry", "split", "driver_give", "team_comment"]);
export const answersNeed = (kind: string): boolean => ANSWERS.has(kind);

export interface NextRoom {
  el: HTMLElement;
  acted(): Promise<void>;
}

// needs reads the caller's needs across rooms; read is told how many there are.
export function mountNextRoom(room: string, needs: () => Promise<NeedsPage>, read: (count: number) => void = () => {}): NextRoom {
  const root = el("p", { className: "next-room", hidden: true });
  root.setAttribute("role", "status");
  let asked = 0;
  const show = (n: (NeedItem & { room?: string }) | undefined) => {
    root.hidden = !n;
    if (!n) return root.replaceChildren();
    const link = el("a", { href: cardLink(n.room!, n), textContent: `Next waiting room: ${n.issue ? `#${n.issue}` : n.room!}` });
    link.append(" ", icon("chevron"));
    root.replaceChildren(link);
  };
  return {
    el: root,
    async acted() {
      const mine = ++asked;
      try {
        const items = (await needs()).items ?? [];
        if (mine !== asked) return;
        read(items.length);
        show(items.find((n) => n.room && n.room !== room));
      } catch { if (mine === asked) show(undefined); }
    },
  };
}
