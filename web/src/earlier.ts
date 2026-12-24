// SPDX-License-Identifier: Apache-2.0

// The page opens a long log at its tail. earlier says how many events came before it, and loads them
// into views of their own above the transcript: the live conversation and its trim stay untouched.

import { busy } from "./busy";
import type { RoomEvent } from "./conn";
import { button, el } from "./controls";
import { maxRows } from "./limits";
import type { Views } from "./roomview";

const pageSize = 500; // the route's own limit
const count = new Intl.NumberFormat("en-US");

export interface Earlier {
  el: HTMLElement;
  // starts takes the first event the page was sent; only the first call counts, so a reconnect says nothing.
  starts(seq: number): void;
  dispose(): void;
}

// mountEarlier: load is one page of the log after a seq, views mounts a chat and its raw log into an
// element, and before runs when the reader asks, so the page can stop following the tail.
export function mountEarlier(o: { load: (after: number, limit: number) => Promise<RoomEvent[]>; views: (el: HTMLElement) => Views;
  before?: () => void; max?: number }): Earlier {
  const max = o.max ?? maxRows; // the most a view holds: a longer log takes a press for each block
  const root = el("div", { className: "earlier" });
  const line = el("p", { className: "earlier-line", hidden: true });
  const text = el("span");
  const status = el("span", { className: "earlier-status" });
  status.setAttribute("role", "status");
  const mounted: Views[] = [];
  let first = 0; // the first seq on the page, 0 until one is known
  const show = () => {
    const n = first - 1;
    line.hidden = n < 1;
    text.textContent = `${count.format(n)} earlier ${n === 1 ? "event" : "events"} not shown`;
  };
  const read = async (from: number, to: number) => {
    const out: RoomEvent[] = [];
    for (let after = from - 1; after < to;) {
      const page = await o.load(after, pageSize);
      out.push(...page.filter((e) => e.seq <= to));
      if (page.length === 0) break;
      after = page[page.length - 1].seq;
    }
    return out;
  };
  const load = button("Load them", "load-earlier", () => {
    o.before?.();
    status.textContent = "";
    void busy(load, "Loading…", async () => {
      const [from, to] = [Math.max(1, first - max), first - 1];
      const events = await read(from, to); // all of them before any is drawn: a failure leaves no half block
      const block = el("section", { className: "earlier-events", tabIndex: -1 });
      block.setAttribute("aria-label", `Events ${count.format(from)} to ${count.format(to)}`);
      const v = o.views(block);
      for (const e of events) v.apply(e);
      v.counters(`events ${from} to ${to}`);
      mounted.push(v);
      line.after(block);
      first = from;
      block.focus({ preventScroll: true });
    }).then(show, (e: unknown) => { status.textContent = `Not loaded: ${e instanceof Error ? e.message : String(e)}`; });
  });
  line.append(text, " ", load, " ", status);
  root.append(line);
  return {
    el: root,
    starts(seq) {
      if (first) return;
      first = seq;
      show();
    },
    dispose() { for (const v of mounted) v.destroy?.(); },
  };
}
