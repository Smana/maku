// SPDX-License-Identifier: Apache-2.0

// The rooms table: one row of GET /api/rooms as data, its order and search, and its cells. The
// Rooms list (view.ts) renders it, and view.ts re-exports the names it exported before the move.

import { keepPlace } from "./keep";
import { reasonText } from "./reasons";
import { plural, timeEl } from "./format";
import { statusIcon } from "./icons";
import { needType, needTypeRank } from "./needs";
import { ago } from "./summary";

// One row of GET /api/rooms (docs/reference/api.md). lastEventAt is omitted for a room with no event.
export interface RoomRow {
  id: string; phase: string; owner: string; driver: string; dataClass: string; lastSeq: number;
  repository?: string; issue?: number; title?: string; author?: string; task?: string; pr?: number;
  following?: boolean; needsYou?: number;
  need?: { kind: string; type?: string; id: string; what: string; url?: string };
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
function lastMs(row: RoomRow): number {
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

// The room list's sortable columns, and the order each takes on its first click: activity and
// numbers newest first, a repository A to Z, a status most severe first.
export type SortKey = "last" | "task" | "repo" | "status" | "pr";
export type SortDir = "asc" | "desc";
export interface RoomSort { key: SortKey; dir: SortDir }
export const SORT_COLUMNS: { key: SortKey; label: string; first: SortDir }[] = [
  { key: "task", label: "Task", first: "desc" },
  { key: "repo", label: "Repository", first: "asc" },
  { key: "status", label: "Status", first: "asc" },
  { key: "pr", label: "PR", first: "desc" },
  { key: "last", label: "Last activity", first: "desc" },
];
export const DEFAULT_SORT: RoomSort = { key: "last", dir: "desc" };
export const SORT_STORAGE_KEY = "maku:rooms-sort";

// STATUS_SEVERITY ranks the broker's status kinds (internal/summary runstatus.go) most severe
// first: what failed or waits on a person (failed, waiting for you, escalated or a question on
// the issue) together on top, then a PR to review, another approver, the live and queued runs,
// and the ended ones. A kind this page predates, or no status, sorts last.
export const STATUS_SEVERITY = ["failed", "waiting-you", "waiting", "waiting-pr", "waiting-other", "running", "queued", "stopped", "done"];

function statusRank(row: RoomRow): number {
  const i = STATUS_SEVERITY.indexOf(row.status?.kind ?? "");
  return i >= 0 ? i : STATUS_SEVERITY.length;
}

// isDefaultSort: the one order that pins the rooms that need you on top.
export function isDefaultSort(s: RoomSort): boolean {
  return s.key === DEFAULT_SORT.key && s.dir === DEFAULT_SORT.dir;
}

// nextSort is the order a click on a column's header asks for: the same column reverses, another
// starts in its natural order.
export function nextSort(cur: RoomSort, key: SortKey): RoomSort {
  if (cur.key === key) return { key, dir: cur.dir === "asc" ? "desc" : "asc" };
  return { key, dir: SORT_COLUMNS.find((c) => c.key === key)?.first ?? "asc" };
}

// readSort is the stored order, or the default when unset, unreadable or the storage throws (a
// private window); storeSort keeps a choice, and a refused write only loses it on reload.
export function readSort(store?: Storage): RoomSort {
  try {
    const v = JSON.parse((store ?? localStorage).getItem(SORT_STORAGE_KEY) ?? "null") as Partial<RoomSort> | null;
    if (v && SORT_COLUMNS.some((c) => c.key === v.key) && (v.dir === "asc" || v.dir === "desc")) return { key: v.key!, dir: v.dir };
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

// rowCells is a room's table cells as text: the task it works on when it has one, else the room alone (#50).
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

// statusCell is the room page's status line, compact: the kind's accent, the icon and the words, as
// plain text with no live region (a list of them would chatter). The raw phase is the tooltip. A row
// without a status shows the phase as the room page's phase chip, as before, with no tooltip to repeat it.
export function statusCell(st: RowStatus | undefined, phase: string): HTMLElement {
  const td = cell("td");
  td.className = "status";
  if (!st?.kind) {
    const chip = document.createElement("span");
    chip.className = "chip chip-phase";
    chip.textContent = phase;
    td.append(chip);
    return td;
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
  td.title = phase;
  td.append(line);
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

// srText is what a pill's tooltip adds, for a reader who has no pointer.
function srText(text: string): HTMLSpanElement {
  const s = document.createElement("span");
  s.className = "sr-only";
  s.textContent = text;
  return s;
}

// roomRow is one room's row: the needs pill, the task link, the repository, the status, the PR, the
// last activity and the room id.
export function roomRow(row: RoomRow, now: Date): HTMLTableRowElement {
  const c = rowCells(row, now);
  const needs = cell("td");
  if (c.needs) {
    const pill = document.createElement("span");
    pill.className = "needs-pill";
    const t = rowNeedType(row);
    if (t) {
      pill.dataset.type = t;
      pill.textContent = t;
      pill.title = `${t} · ${plural(row.needsYou!, "needs you", "need you")}`;
      if (row.needsYou! > 1) pill.append(srText(`, ${plural(row.needsYou!, "needs you", "need you")}`));
    } else {
      pill.textContent = c.needs;
      pill.title = plural(row.needsYou!, "needs you", "need you");
      pill.append(srText(row.needsYou === 1 ? " needs you" : " need you"));
    }
    needs.append(pill);
  }
  // The task link is stretched over its row in CSS (.task-link::after), so the whole row
  // opens the room with no click handler: one link for the keyboard and assistive tech.
  const a = document.createElement("a");
  a.className = "task-link";
  a.href = `/r/${encodeURIComponent(row.id)}`;
  a.textContent = c.task;
  const repo = cell("td", c.repo);
  repo.className = "repo";
  const status = statusCell(row.status, c.phase);
  const t = lastMs(row);
  const last = cell("td", t ? timeEl(now.getTime() - t, new Date(t).toISOString(), "ago") : "—");
  const code = document.createElement("code");
  code.textContent = c.id;
  const id = cell("td", code);
  id.className = "room-id";
  const tr = document.createElement("tr");
  tr.className = "room-row";
  const task = cell("td", a);
  if (row.project) {
    // A second link in the row: app.css lifts it above the task link's stretched ::after.
    const chip = document.createElement("a");
    chip.className = "chip chip-project";
    chip.href = `/projects/${encodeURIComponent(row.project.id)}`;
    chip.textContent = row.project.title;
    chip.title = `Project: ${row.project.title}`;
    task.append(" ", chip);
  }
  const by = authorChip(row.author);
  if (by) task.append(" ", by);
  tr.append(needs, task, repo, status, cell("td", c.pr), last, id);
  return tr;
}

// What renderRoomsTable shows: the rows in the order to show them, the order the header marks, the
// clock the "ago" cells read, what a click on a sortable header asks for, and the table's name.
export interface RoomsTableOptions { rows: RoomRow[]; sort: RoomSort; now: Date; onSort(next: RoomSort): void; label: string }

// The table's column headers, in order. One that SORT_COLUMNS names holds a sort button.
const COLUMNS = ["Needs you", "Task", "Repository", "Status", "PR", "Last activity", "Room"];

interface Mounted {
  table: HTMLTableElement;
  tbody: HTMLTableSectionElement;
  heads: Map<SortKey, { th: HTMLElement; arrow: HTMLElement }>;
  opts: RoomsTableOptions;
}

// One table per host, so that a second call updates the first call's table. Weak: a host that
// leaves the page takes its entry with it.
const mounted = new WeakMap<HTMLElement, Mounted>();

function build(opts: RoomsTableOptions): Mounted {
  const table = document.createElement("table");
  table.className = "rooms room-list";
  const m: Mounted = { table, tbody: document.createElement("tbody"), heads: new Map(), opts };
  const head = document.createElement("tr");
  for (const h of COLUMNS) {
    const col = SORT_COLUMNS.find((c) => c.label === h);
    if (!col) {
      head.append(cell("th", h));
      continue;
    }
    const b = document.createElement("button");
    b.type = "button";
    b.className = "sort";
    b.dataset.sort = col.key;
    const arrow = document.createElement("span");
    arrow.className = "sort-arrow";
    arrow.setAttribute("aria-hidden", "true");
    b.append(h, arrow);
    // m.opts is the last render's: the click reads the order the table shows now.
    b.onclick = () => m.opts.onSort(nextSort(m.opts.sort, col.key));
    const th = cell("th", b);
    m.heads.set(col.key, { th, arrow });
    head.append(th);
  }
  const thead = document.createElement("thead");
  thead.append(head);
  table.append(thead, m.tbody);
  return m;
}

// renderRoomsTable builds the <table class="rooms"> with its sortable header and one row per room.
// The rows are shown in the order given: the caller orders them (sortRooms), and opts.sort only
// marks the header. The first call for a host appends the table to it; a later call for the same
// host updates that table in place, so a header button keeps its focus through a sort, and a room
// link that had the focus is focused again once its row is rebuilt. A click on a sortable header
// calls opts.onSort with the next order and changes nothing: the caller renders again.
export function renderRoomsTable(host: HTMLElement, opts: RoomsTableOptions): HTMLTableElement {
  let m = mounted.get(host);
  if (!m) {
    m = build(opts);
    mounted.set(host, m);
  }
  m.opts = opts;
  m.table.setAttribute("aria-label", opts.label);
  for (const [key, { th, arrow }] of m.heads) {
    const on = key === opts.sort.key;
    if (on) th.setAttribute("aria-sort", opts.sort.dir === "asc" ? "ascending" : "descending");
    else th.removeAttribute("aria-sort");
    arrow.textContent = on ? (opts.sort.dir === "asc" ? "↑" : "↓") : "";
  }
  const { tbody } = m;
  keepPlace(tbody, () => tbody.replaceChildren(...opts.rows.map((r) => {
    const tr = roomRow(r, opts.now);
    tr.dataset.keep = r.id;
    return tr;
  })));
  if (m.table.parentElement !== host) host.append(m.table);
  return m.table;
}
