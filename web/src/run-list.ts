// SPDX-License-Identifier: Apache-2.0

// An ended room's runs, one closed row each, with what people said and decided between them in time
// order. A row opens the run view (runview.ts), which reads the run's whole log: this list holds none
// of it. Messages and decisions come from the events the page was sent, so older ones may be missing.

import type { RoomEvent } from "./conn";
import { el } from "./controls";
import { decisionNodes } from "./decision";
import { chip, detailParts, personaLabel } from "./flow";
import { absoluteTime, plural, usd } from "./format";
import { span } from "./duration";
import { glyph, glyphFor } from "./glyphs";
import { icon } from "./icons";
import { personNodes } from "./person";
import type { FlowNode } from "./summary";

const maxSaid = 200;

export interface RunList {
  el: HTMLElement;
  apply(e: RoomEvent): void;
  set(nodes: FlowNode[]): void;
}

const isSaid = (e: RoomEvent) => e.actor.kind === "human"
  && ((e.type === "message" && e.payload?.kind !== "team_comment" && !!String(e.payload?.text ?? "").trim()) || e.type === "approval_decided");

function facts(n: FlowNode): string {
  const d = detailParts(n, NaN); // no clock: a run with no end says no duration
  const calls = n.tools.ok + n.tools.failed;
  return [d.ms === undefined ? "" : span(d.ms), calls ? plural(calls, "tool call") : "", n.tools.failed ? `${n.tools.failed} failed` : "",
    n.microUSD ? usd(n.microUSD) : ""].filter(Boolean).join(" · ");
}

// mountRunList: select opens a run; show takes the reader to an event in the log.
export function mountRunList(o: { select: (run: string) => void; show: (seq: number) => void; you: () => string | undefined;
  login?: (principal: string) => string | undefined }): RunList {
  const root = el("div", { className: "run-list" });
  const ol = el("ol");
  ol.setAttribute("aria-label", "Runs and what people said");
  root.append(ol);
  const said = new Map<number, RoomEvent>();
  const asked = new Map<string, RoomEvent>();
  let nodes: FlowNode[] | undefined;
  let first = Infinity; // the oldest event the page was sent
  let shown = "";

  const runRow = (n: FlowNode) => {
    const b = el("button", { type: "button", className: "run-row" });
    b.dataset.run = n.run;
    const c = chip(n);
    const mark = el("span", { className: "rail-chip", textContent: c.text === "✓" ? "✓ finished" : c.text });
    mark.dataset.kind = c.kind;
    b.append(icon("chevron"), glyph(glyphFor(n.persona, n.role)),
      el("span", { className: "run-name", textContent: personaLabel(n.persona || n.role) + (n.round > 1 ? ` · round ${n.round}` : "") }),
      mark, el("span", { className: "run-facts", textContent: facts(n) }));
    b.onclick = () => o.select(n.run);
    return b;
  };
  const saidRow = (e: RoomEvent) => {
    const b = el("button", { type: "button", className: "run-said", title: "Show it in the log" });
    b.dataset.seq = String(e.seq);
    const you = o.you();
    const login = o.login?.(e.actor.id);
    if (e.type === "message") {
      const who = e.actor.id === you ? [el("span", { className: "run-said-who", textContent: "You" })] : personNodes(e.actor.id, { login, cls: "run-said-who" });
      b.append(...who, " ",
        el("span", { className: "run-said-text", textContent: String(e.payload.text).replace(/\s+/g, " ").trim() }), " ");
    } else {
      const text = el("span", { className: "run-said-text" });
      text.append(...decisionNodes(e, asked.get(String(e.payload?.approvalId)), you, login));
      b.append(text, " ");
    }
    b.append(el("time", { dateTime: e.ts, textContent: absoluteTime(e.ts) }));
    b.onclick = () => o.show(e.seq);
    return b;
  };

  const draw = () => {
    if (!nodes) return;
    const key = JSON.stringify([nodes, [...said.keys()], asked.size, first > 1, o.you()]);
    if (key === shown) return;
    shown = key;
    let at = 0; // a run with no start stands after the one before it
    const items = [
      ...nodes.map((n) => ({ at: (at = Date.parse(n.startedAt ?? "") || at), seq: n.fromSeq, row: runRow(n) })),
      ...[...said.values()].map((e) => ({ at: Date.parse(e.ts) || 0, seq: e.seq, row: saidRow(e) })),
    ].sort((a, b) => a.at - b.at || a.seq - b.seq);
    const held = document.activeElement instanceof HTMLElement && ol.contains(document.activeElement) ? document.activeElement.dataset : undefined;
    ol.replaceChildren(...items.map((i) => { const li = el("li"); li.append(i.row); return li; }));
    root.querySelector(".run-list-earlier")?.remove();
    if (first > 1 && first !== Infinity) root.prepend(el("p", { className: "run-list-earlier", textContent: "Older messages are in each run's own log." }));
    if (held) [...ol.querySelectorAll<HTMLElement>("button")].find((b) => held.run ? b.dataset.run === held.run : b.dataset.seq === held.seq)?.focus({ preventScroll: true });
  };

  return {
    el: root,
    apply(e) {
      const start = e.seq <= 1 && first > 1; // the log's own start is in: nothing older is missing
      first = Math.min(first, e.seq);
      if (e.type === "approval_requested") asked.set(String(e.payload?.approvalId), e);
      if (!isSaid(e) || said.has(e.seq)) {
        if (start || e.type === "approval_requested") draw(); // older events, loaded after the list was drawn (earlier.ts)
        return;
      }
      said.set(e.seq, e);
      if (said.size > maxSaid) said.delete(Math.min(...said.keys())); // the reader may load older ones last
      draw();
    },
    set(next) { nodes = next; draw(); },
  };
}
