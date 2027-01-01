// SPDX-License-Identifier: Apache-2.0

// The Rooms list: what waits for you first, then what runs, what waits on something else, and what
// ended. One two-line row serves every width. The rows' order and words come from rooms-table.ts.

import { el } from "./controls";
import { plural, timeEl } from "./format";
import { keepPlace } from "./keep";
import { outLink } from "./links";
import { needType } from "./needs";
import { authorChip, lastMs, rowCells, statusLineOf, type RoomRow } from "./rooms-table";

export type GroupKey = "needs" | "running" | "waiting" | "finished";
const GROUPS: [GroupKey, string][] = [
  ["needs", "Needs you"], ["running", "Running"], ["waiting", "Waiting"], ["finished", "Finished"],
];

// groupOf is the one group a row belongs to. A status kind this page predates, or none, waits: a room
// is never called finished on a guess.
export function groupOf(row: RoomRow): GroupKey {
  if ((row.needsYou ?? 0) > 0) return "needs";
  switch (row.status?.kind) {
    case "waiting-you": return "needs";
    case "running":
    case "queued": return "running";
    case "finished":
    case "done":
    case "failed":
    case "stopped": return "finished";
    default: return "waiting";
  }
}

// cardLink is the address of a need's card in its room (room.ts lands on it).
export function cardLink(room: string, need?: { kind: string; id: string }): string {
  const card = need?.kind === "approval" ? `approval-${encodeURIComponent(need.id)}`
    : need?.kind === "capability_approval" ? `capability-${encodeURIComponent(need.id)}`
    : need?.kind === "mention" ? "team" : "needs-title";
  return `/r/${encodeURIComponent(room)}#${card}`;
}

// roomAct is the act a row that needs you names, and the link to its card in the room. The list only
// links: the act itself stays on the card, beside what it decides.
export function roomAct(row: RoomRow): { label: string; href: string } | undefined {
  if (groupOf(row) !== "needs") return undefined;
  const n = row.need;
  let label = "Review";
  if (n?.kind === "mention") label = "Reply";
  else if (n && (n.type || needType(n.kind)) === "question") label = "Answer";
  else if (n?.waitsFor) label = "Decide";
  else if ((n?.kind === "recovery" || n?.kind === "failed_check") && !n.retryHeld) label = "Retry";
  return { label, href: cardLink(row.id, n) };
}

// roomItem is one room: its title, then its status, repository, pull request and age.
export function roomItem(row: RoomRow, now: Date): HTMLLIElement {
  const c = rowCells(row, now);
  const li = el("li", { className: "room-row" });
  li.dataset.keep = row.id;
  // Stretched over its row in CSS (.task-link::after): one link opens the room, with no click handler.
  const title = el("a", { className: "task-link", href: `/r/${encodeURIComponent(row.id)}`, textContent: c.task, title: `Room ${row.id}` });
  const meta = el("div", { className: "room-meta" });
  meta.append(statusLineOf(row.status, c.phase));
  if ((row.needsYou ?? 0) > 1) meta.append(el("span", { textContent: plural(row.needsYou!, "needs you", "need you") }));
  if (c.repo) meta.append(el("span", { className: "repo", textContent: c.repo }));
  if (row.pr) {
    const text = `PR #${row.pr}`;
    // An older broker sends no link; the number then stays text.
    meta.append(row.prURL ? outLink(text, row.prURL) : el("span", { textContent: text }));
  }
  const t = lastMs(row);
  if (t) meta.append(timeEl(now.getTime() - t, new Date(t).toISOString(), "ago"));
  if (row.project) {
    const chip = el("a", { className: "chip chip-project", href: `/projects/${encodeURIComponent(row.project.id)}`, textContent: row.project.title });
    chip.title = `Project: ${row.project.title}`;
    meta.append(chip);
  }
  const by = authorChip(row.author);
  if (by) meta.append(by);
  li.append(title, meta);
  const act = roomAct(row);
  if (act) {
    const a = el("a", { className: "room-act", href: act.href, textContent: act.label });
    a.setAttribute("aria-label", `${act.label}: ${c.task}`);
    li.append(a);
  }
  return li;
}

// PAGE is how many rows a group shows, and how many more each press adds.
export const PAGE = 50;

// rows are in the order to show them, which each group keeps; closed shows them under one heading.
export interface RoomListOptions { rows: RoomRow[]; now: Date; closed?: boolean; empty: string }

// How far each group of a host is open. Weak: a host that leaves the page takes its entry with it.
const opened = new WeakMap<HTMLElement, Record<string, number>>();

// renderRoomList fills host with the groups that hold a room, or with why there is none. The focus
// stays on the same room, and a group opened further stays open.
export function renderRoomList(host: HTMLElement, o: RoomListOptions): void {
  const open = opened.get(host) ?? {};
  opened.set(host, open);
  if (o.rows.length === 0) {
    host.replaceChildren(el("p", { className: "rooms-empty", textContent: o.empty }));
    return;
  }
  const groups: [string, string, RoomRow[]][] = o.closed ? [["closed", "Closed in the last 30 days", o.rows]]
    : GROUPS.map(([key, label]) => [key, label, o.rows.filter((r) => groupOf(r) === key)]);
  keepPlace(host, () => host.replaceChildren(...groups.filter(([, , rows]) => rows.length > 0).map(([key, label, rows]) => {
    const section = el("section", { className: "room-group" });
    section.dataset.group = key;
    const h = el("h2", { id: `rooms-${key}`, textContent: `${label} ` });
    h.append(el("span", { className: "room-group-count", textContent: String(rows.length) }));
    section.setAttribute("aria-labelledby", h.id);
    const show = open[key] ?? PAGE;
    const ul = el("ul", { className: "room-items" });
    ul.append(...rows.slice(0, show).map((r) => roomItem(r, o.now)));
    section.append(h, ul);
    if (rows.length > show) {
      const more = el("button", { type: "button", className: "rooms-more", textContent: `Show ${Math.min(PAGE, rows.length - show)} more` });
      more.dataset.act = `more-${key}`;
      more.onclick = () => {
        open[key] = show + PAGE;
        renderRoomList(host, o);
        // On to the first row it added: the button moved away, or is gone.
        host.querySelectorAll<HTMLElement>(`[data-group="${key}"] .task-link`)[show]?.focus();
      };
      section.append(more);
    }
    return section;
  })));
}

// moveRoom puts the focus on the next room's title (by is 1) or the previous one's (-1), from the row
// that holds it; from anywhere else, on the first. Enter then opens it, as on any link.
export function moveRoom(host: HTMLElement, by: 1 | -1): void {
  const links = [...host.querySelectorAll<HTMLElement>(".task-link")];
  const at = links.findIndex((a) => a.closest(".room-row")!.contains(document.activeElement));
  links[at < 0 ? 0 : Math.min(links.length - 1, Math.max(0, at + by))]?.focus();
}
