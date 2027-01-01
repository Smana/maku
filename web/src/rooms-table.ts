// SPDX-License-Identifier: Apache-2.0

// One row of GET /api/rooms as data: its order, its search and its words. The Rooms list
// (rooms-list.ts) and the project pages' tables (projects.ts) draw it.

import { reasonText } from "./reasons";
import { statusIcon } from "./icons";
import { needType, needTypeRank } from "./needs";
import { ago } from "./summary";

// One row of GET /api/rooms (docs/reference/api.md). lastEventAt is omitted for a room with no event.
export interface RoomRow {
  id: string; phase: string; owner: string; driver: string; dataClass: string; lastSeq: number;
  repository?: string; issue?: number; title?: string; author?: string; task?: string; pr?: number;
  prURL?: string; // the pull request on GitHub; absent from an older broker
  following?: boolean; needsYou?: number;
  need?: { kind: string; type?: string; id: string; what: string; url?: string; retryHeld?: boolean; waitsFor?: { issue: number; why: string } };
  lastEventAt?: string;
  // status is the room page's status line, computed by the broker (summary.StatusLine): fixed words
  // and numbers, never agent text. Absent from an older broker, or when it does not know the state.
  status?: RowStatus;
  // coordination is a coordination parent's family as the broker filtered it for this viewer
  // (internal/summary CoordinationOverview): a compact line, not a second needs list.
  coordination?: { planVersion: number; restrictedChildren: number; recoveryCode?: string;
    children: { id: string; phase?: string; reason?: string; issueURL?: string; prURL?: string; dependsOn: string[] }[] };
  // project is the maku project the room's issue belongs to, when the viewer may see it.
  project?: { id: string; title: string };
}

// familyLine is a parent's family on one line, as maku's overview writes it.
function familyLine(c: NonNullable<RoomRow["coordination"]>): string {
  let s = `family v${c.planVersion}: ${c.children.map((ch) => [ch.id, ch.phase].filter(Boolean).join(" ")).join(", ")}`;
  if (c.restrictedChildren > 0) s += ` (+${c.restrictedChildren} restricted)`;
  if (c.recoveryCode) s += `. Next: ${reasonText(c.recoveryCode)}`;
  return s;
}

export interface RowStatus { kind: string; icon: string; text: string }

// lastMs is a row's last event in ms, 0 when omitted, zero or unreadable (never 1970 on screen).
export function lastMs(row: RoomRow): number {
  const t = Date.parse(row.lastEventAt ?? "");
  return isNaN(t) || t < Date.UTC(2000, 0, 1) ? 0 : t;
}

// rowNeedType is the inbox type of what a room waits on, the broker's or else read from the need's
// kind; "" when it waits on nothing.
export function rowNeedType(row: RoomRow): string {
  if (!row.need) return "";
  return row.need.type || needType(row.need.kind);
}

// needsFirst puts the rooms that need a human first (in the five-type inbox urgency order when a
// need is present: question, plan, review, blocked, failed), then the most recent activity, then id.
function needsFirst(a: RoomRow, b: RoomRow): number {
  const an = a.needsYou ?? 0;
  const bn = b.needsYou ?? 0;
  if ((an > 0) !== (bn > 0)) return bn > 0 ? 1 : -1;
  if (an > 0 && bn > 0) {
    const at = rowNeedType(a);
    const bt = rowNeedType(b);
    if (at || bt) {
      const diff = needTypeRank(at) - needTypeRank(bt);
      if (diff !== 0) return diff;
    }
    if (bn !== an) return bn - an;
  }
  return lastMs(b) - lastMs(a) || byId(a, b);
}

function byId(a: RoomRow, b: RoomRow): number {
  return a.id < b.id ? -1 : a.id > b.id ? 1 : 0;
}

// The orders the list offers. Each applies inside a group.
export type SortKey = "last" | "task" | "repo" | "status" | "pr";
export type SortDir = "asc" | "desc";
export interface RoomSort { key: SortKey; dir: SortDir }
export const SORTS: { label: string; sort: RoomSort }[] = [
  { label: "Latest activity", sort: { key: "last", dir: "desc" } },
  { label: "Oldest activity", sort: { key: "last", dir: "asc" } },
  { label: "Newest issue", sort: { key: "task", dir: "desc" } },
  { label: "Newest pull request", sort: { key: "pr", dir: "desc" } },
  { label: "Repository, A to Z", sort: { key: "repo", dir: "asc" } },
  { label: "Most severe status", sort: { key: "status", dir: "asc" } },
];
export const DEFAULT_SORT: RoomSort = { key: "last", dir: "desc" };
export const SORT_STORAGE_KEY = "maku:rooms-sort";

// STATUS_SEVERITY ranks the broker's status kinds (internal/summary runstatus.go) most severe
// first: what failed or waits on a person (failed, waiting for you, escalated or a question on
// the issue) together on top, then a PR to review, another approver, the live and queued runs,
// and the ended ones. A kind this page predates, or no status, sorts last.
export const STATUS_SEVERITY = ["failed", "waiting-you", "waiting", "waiting-pr", "waiting-other", "running", "queued", "stopped", "finished", "done"];

function statusRank(row: RoomRow): number {
  const i = STATUS_SEVERITY.indexOf(row.status?.kind ?? "");
  return i >= 0 ? i : STATUS_SEVERITY.length;
}

// isDefaultSort: the one order that pins the rooms that need you on top.
export function isDefaultSort(s: RoomSort): boolean {
  return s.key === DEFAULT_SORT.key && s.dir === DEFAULT_SORT.dir;
}

// readSort is the stored order, or the default when unset, unreadable, no longer offered or the storage throws (a
// private window); storeSort keeps a choice, and a refused write only loses it on reload.
export function readSort(store?: Storage): RoomSort {
  try {
    const v = JSON.parse((store ?? localStorage).getItem(SORT_STORAGE_KEY) ?? "null") as Partial<RoomSort> | null;
    const known = SORTS.find((o) => o.sort.key === v?.key && o.sort.dir === v?.dir);
    if (known) return { ...known.sort };
  } catch { /* the default */ }
  return { ...DEFAULT_SORT };
}

export function storeSort(s: RoomSort, store?: Storage): void {
  try {
    (store ?? localStorage).setItem(SORT_STORAGE_KEY, JSON.stringify(s));
  } catch { /* holds for this page */ }
}

// sortValue is a row's value under a column, undefined when it has none: those sort last whichever
// way the column runs.
function sortValue(row: RoomRow, key: SortKey): number | string | undefined {
  switch (key) {
    case "last": return lastMs(row) || undefined;
    case "task": return row.issue || undefined;
    case "pr": return row.pr || undefined;
    case "repo": return row.repository?.toLowerCase() || undefined;
    case "status": return statusRank(row);
  }
}

// sortRooms orders the loaded rows by the chosen column. The default (last activity, newest
// first) keeps the rooms that need you pinned on top; any other drops the pin. Ties fall to the
// issue number, newest first, then the room id: fields a refresh does not change, so an
// unchanged list keeps its order and rows do not jump.
export function sortRooms(rows: RoomRow[], sort: RoomSort = DEFAULT_SORT): RoomRow[] {
  if (isDefaultSort(sort)) return [...rows].sort(needsFirst);
  const sign = sort.dir === "asc" ? 1 : -1;
  return [...rows].sort((a, b) => {
    const av = sortValue(a, sort.key);
    const bv = sortValue(b, sort.key);
    if (av !== bv) {
      if (av === undefined) return 1;
      if (bv === undefined) return -1;
      return (av < bv ? -1 : 1) * sign;
    }
    return (b.issue ?? 0) - (a.issue ?? 0) || byId(a, b);
  });
}

// matchesQuery is the search box's filter over the loaded rows, case-insensitive: a number, with
// or without its #, matches an issue or a PR by that exact number (#57 is not #579); any text
// matches the title, repository, room id or author (with or without a leading @).
export function matchesQuery(row: RoomRow, query: string): boolean {
  const q = query.trim().toLowerCase();
  if (!q) return true;
  const n = /^#(\d+)$/.exec(q) ?? /^(\d+)$/.exec(q);
  if (n && (row.issue === Number(n[1]) || row.pr === Number(n[1]))) return true;
  if (q.startsWith("#") && n) return false;
  const authorQ = q.startsWith("@") ? q.slice(1) : q;
  if (authorQ && row.author && row.author.toLowerCase().includes(authorQ)) return true;
  return [row.title, row.repository, row.id].some((f) => !!f && f.toLowerCase().includes(q));
}

// rowCells is a room's facts as text: the task it works on when it has one, else the room alone (#50).
export function rowCells(row: RoomRow, now: Date): { needs: string; task: string; repo: string; phase: string; pr: string; last: string; id: string } {
  const t = lastMs(row);
  return {
    needs: row.needsYou ? String(row.needsYou) : "",
    task: row.issue ? [`#${row.issue}`, row.title ?? ""].filter(Boolean).join(" ") : `Room ${row.id}`,
    repo: row.repository ?? "",
    phase: [row.task || row.phase || "Open", row.coordination ? familyLine(row.coordination) : ""].filter(Boolean).join(" · "),
    pr: row.pr ? `#${row.pr}` : "",
    last: t ? ago(new Date(t).toISOString(), now.getTime()) : "",
    id: row.id,
  };
}

// cell is a table cell holding kids; a th is a column header.
export function cell(tag: "td" | "th", ...kids: (Node | string)[]): HTMLElement {
  const c = document.createElement(tag);
  if (tag === "th") c.scope = "col";
  c.append(...kids);
  return c;
}

// statusLineOf is the room page's status line, compact: the kind's accent, the icon and the words, as
// plain text with no live region (a list of them would chatter). The raw phase is the tooltip. A row
// without a status shows the phase as the room page's phase chip, with no tooltip to repeat it.
export function statusLineOf(st: RowStatus | undefined, phase: string): HTMLElement {
  if (!st?.kind) {
    const chip = document.createElement("span");
    chip.className = "chip chip-phase";
    chip.textContent = phase;
    return chip;
  }
  const line = document.createElement("span");
  line.className = "row-status";
  line.dataset.kind = st.kind;
  const icon = document.createElement("span");
  icon.className = "row-status-icon";
  icon.setAttribute("aria-hidden", "true"); // the words say it all
  const svg = statusIcon(st.kind);
  if (svg) icon.append(svg);
  else icon.textContent = st.icon; // a kind this page predates: the broker's character
  const words = document.createElement("span");
  words.className = "row-status-words";
  // The list does not tick between refreshes: a run's age in seconds would stand still, so it is left out.
  words.textContent = st.kind === "running" ? st.text.replace(/(?:, | — )\d+ s$/, "") : st.text;
  line.append(icon, " ", words);
  line.title = phase;
  return line;
}

// statusCell is that line in a table's cell.
export function statusCell(st: RowStatus | undefined, phase: string): HTMLElement {
  const line = statusLineOf(st, phase);
  const td = cell("td", line);
  td.className = "status";
  td.title = line.title;
  line.removeAttribute("title");
  return td;
}

// authorChip renders a task author's GitHub login as untrusted text ("by @login"), or undefined when empty.
export function authorChip(author?: string): HTMLSpanElement | undefined {
  const login = author?.trim().replace(/^@/, "");
  if (!login) return undefined;
  const chip = document.createElement("span");
  chip.className = "chip chip-author";
  chip.textContent = chip.title = `by @${login}`;
  return chip;
}
