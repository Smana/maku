// SPDX-License-Identifier: Apache-2.0

import { busy } from "./busy";
import { renderFetchError } from "./controls";
import { plural } from "./format";
import { api, nav, SignInRequired } from "./api";
import { type AutoRefreshOptions, mountAutoRefresh } from "./autorefresh";
import { icon } from "./icons";
import { maxRows } from "./limits";
import { NEED_TYPES } from "./needs";
import {
  cell, matchesQuery, readSort, renderRoomsTable, rowCells, rowNeedType, sortRooms, storeSort,
  type RoomRow, type RoomSort,
} from "./rooms-table";
import { mountShell } from "./shell";
import type { ThemeController } from "./theme";
import { canonicalRepository, uniqueRepositories } from "./repository";
import { addTaskRepositories, newTaskForm, offerServedRepositories, prefillTaskProject, restoreTaskPlan } from "./newtask";

// The rooms table's rows, order and cells live in rooms-table.ts. They stay importable from here.
export {
  DEFAULT_SORT, isDefaultSort, matchesQuery, nextSort, readSort, rowCells, SORT_COLUMNS, SORT_STORAGE_KEY, sortRooms, STATUS_SEVERITY,
  storeSort, type RoomRow, type RoomSort, type RowStatus, type SortDir, type SortKey,
} from "./rooms-table";

// A room's rows by seq, in seq order on the page. A resume the broker clamped can
// resend a seq: its row is replaced in place, never doubled, and one no longer held
// goes back in order.
export class RoomLog {
  private rows = new Map<number, HTMLElement>();
  private seqs: number[] = []; // the held seqs, ascending
  constructor(private el: HTMLElement, private cap = maxRows) {}

  put(seq: number, row: HTMLElement) {
    const old = this.rows.get(seq);
    if (old) {
      old.replaceWith(row);
      this.rows.set(seq, row);
      return;
    }
    let i = this.seqs.length;
    while (i > 0 && this.seqs[i - 1] > seq) i--; // from the end: live events land there
    const next = i < this.seqs.length ? this.rows.get(this.seqs[i]) : undefined;
    if (next) next.before(row); else this.el.append(row);
    this.seqs.splice(i, 0, seq);
    this.rows.set(seq, row);
    while (this.seqs.length > this.cap) {
      const s = this.seqs.shift()!;
      this.rows.get(s)?.remove();
      this.rows.delete(s);
    }
  }
}

// closed asks for the closed rooms instead (the factory deleted their Room objects): mine and
// needs me mean nothing there, so they are left out.
// closedCount asks the default view to also count the closed view's rooms (X-Rooms-Closed): the
// page asks on its first load and on a new repository, not on each refresh.
export interface RoomFilters { mine?: boolean; needsMe?: boolean; following?: boolean; repo?: string; closed?: boolean; closedCount?: boolean; q?: string; project?: string }

// The closed view's window, as the API bounds it (humanapi closedWindow).
const closedDays = 30;

function roomsURL(f: RoomFilters): string {
  const q = new URLSearchParams();
  if (f.closed) q.set("closed", "1");
  else {
    if (f.mine) q.set("mine", "1");
    if (f.needsMe) q.set("needs_me", "1");
    if (f.closedCount) q.set("closed_count", "1");
  }
  if (f.following) q.set("following", "1");
  if (f.repo) q.set("repo", f.repo);
  if (f.project) q.set("project", f.project);
  const s = q.toString();
  return s ? `/api/rooms?${s}` : "/api/rooms";
}

// listRooms renders the room list as a table, the filters and the new-room form, or why it
// cannot: a 401 signs in again; an expired session may also reach fetch as a redirect to
// the IdP, so a failed fetch or a body that is not JSON. The list refreshes on its own
// (autorefresh.ts); refresh carries that control's clock and storage, for tests.
export async function listRooms(app: HTMLElement, get: typeof fetch = fetch, filters: RoomFilters = {}, theme?: ThemeController,
  refresh: AutoRefreshOptions = {}) {
  // closedSeen is the count of closed rooms the last answer carried (X-Rooms-Closed), when it did.
  let closedSeen: number | undefined;
  const fetchRooms = async (f: RoomFilters, say: (msg: string, retry: boolean) => void): Promise<RoomRow[] | undefined> => {
    try {
      const r = await api(roomsURL(f), {}, get);
      if (!r.ok) {
        say(`The room list is unavailable (${r.status}).`, true);
        return;
      }
      const rows = (await r.json()) as RoomRow[];
      const n = Number(r.headers?.get("X-Rooms-Closed") ?? "");
      closedSeen = r.headers?.has("X-Rooms-Closed") && Number.isInteger(n) && n >= 0 ? n : undefined;
      return rows;
    } catch (e) {
      if (e instanceof SignInRequired) say("Signed out.", false);
      else say(`The room list is unavailable (reload to sign in again): ${e instanceof Error ? e.message : String(e)}`, true);
    }
  };
  const params = typeof location !== "undefined" ? new URLSearchParams(location.search) : new URLSearchParams();
  const resolved: RoomFilters = {
    mine: filters.mine ?? (params.get("mine") === "1"),
    needsMe: filters.needsMe ?? (params.get("needs_me") === "1"),
    following: filters.following ?? (params.get("following") === "1"),
    closed: filters.closed ?? (params.get("closed") === "1"),
    repo: canonicalRepository(filters.repo ?? params.get("repo")) || undefined,
    project: [filters.project ?? params.get("project") ?? ""].find((id) => roomId.test(id)),
    closedCount: filters.closedCount,
  };
  const initialQ = filters.q ?? (params.get("q") ?? "");

  // Start the rooms fetch before mounting nav so /api/rooms and /api/install run in parallel while
  // the shell (header, primary nav, toolbar, filters, and loading skeleton) paints immediately.
  const firstPromise = fetchRooms({ ...resolved, closedCount: !resolved.closed }, (m, retry) => {
    app.replaceChildren(retry ? renderFetchError(m, () => void listRooms(app, get, filters, theme, refresh)) : m);
  });
  // closedN is how many rooms the closed view holds for the page's repository filter: the default
  // list reads live Room objects, and the factory deletes a task's Room once it ends.
  let closedN = 0;

  const { main } = mountShell(app, { section: "rooms", title: "Rooms", get, theme });
  main.className = "rooms-main";

  const check = (name: string, label: string, on?: boolean) => {
    const input = document.createElement("input");
    input.type = "checkbox";
    input.name = name;
    input.checked = !!on;
    const l = document.createElement("label");
    l.append(input, ` ${label}`);
    return { input, label: l };
  };
  const mine = check("mine", "Mine", resolved.mine);
  const needsMe = check("needsMe", "Needs me", resolved.needsMe);
  const following = check("following", "Following", resolved.following);
  const needTypeFilter = document.createElement("select");
  needTypeFilter.name = "needType";
  needTypeFilter.setAttribute("aria-label", "Need type");
  const allTypes = document.createElement("option");
  allTypes.value = "";
  allTypes.textContent = "All types";
  needTypeFilter.append(allTypes);
  for (const t of NEED_TYPES) {
    const o = document.createElement("option");
    o.value = o.textContent = t;
    needTypeFilter.append(o);
  }
  const closed = check("closed", "Closed", resolved.closed);
  const setAside = () => {
    mine.input.disabled = needsMe.input.disabled = closed.input.checked;
    needTypeFilter.hidden = closed.input.checked || !needsMe.input.checked;
    if (needTypeFilter.hidden) needTypeFilter.value = "";
  };
  setAside();
  const repo = document.createElement("select");
  repo.name = "repo";
  repo.setAttribute("aria-label", "Repository");
  const all = document.createElement("option");
  all.value = "";
  all.textContent = "All repositories";
  repo.append(all);
  const knownRepos = resolved.repo ? [resolved.repo] : [];
  const syncRepoOptions = (names: string[]) => {
    const current = repo.value || (resolved.repo ?? "");
    // One spelling per repository, lower case: rooms spell their owner as their Room does (#877).
    const merged = uniqueRepositories([...repo.options].map((o) => o.value).concat(names));
    repo.replaceChildren(all);
    for (const name of merged) {
      const o = document.createElement("option");
      o.value = o.textContent = name;
      repo.append(o);
    }
    repo.value = merged.includes(current) ? current : "";
  };
  syncRepoOptions(knownRepos);
  const taskForm = newTaskForm(get, knownRepos);
  taskForm.hidden = true;
  const form = newRoomForm(get);
  form.hidden = true;
  const addTask = document.createElement("button");
  addTask.type = "button";
  addTask.className = "primary";
  addTask.dataset.act = "new-task";
  addTask.textContent = "New task";
  addTask.setAttribute("aria-expanded", "false");
  // The normal way to ask for work: the planner drafts an issue, and the factory works on it.
  addTask.title = "Plans your request into a GitHub issue the factory works on";
  addTask.setAttribute("aria-description", addTask.title);
  let servedOffered = false;
  addTask.onclick = () => {
    form.hidden = true;
    taskForm.hidden = !taskForm.hidden;
    const open = !taskForm.hidden;
    addTask.setAttribute("aria-expanded", String(open));
    syncURL();
    if (open) {
      restoreTaskPlan(taskForm);
      if (!servedOffered) {
        servedOffered = true;
        void offerServedRepositories(taskForm, get);
      }
      taskForm.querySelector<HTMLTextAreaElement>('textarea[name="text"]')?.focus();
    }
  };
  // The advanced path, behind More beside New task: a room tied to no issue, driven by you.
  const more = moreMenu(() => {
    taskForm.hidden = true;
    addTask.setAttribute("aria-expanded", "false");
    syncURL();
    form.hidden = false;
    form.querySelector("select")?.focus();
  });
  const tools = document.createElement("div");
  tools.className = "list-tools";
  const notice = document.createElement("span");
  notice.className = "notice";
  notice.setAttribute("role", "status");
  notice.setAttribute("aria-live", "polite");
  // The project filter comes from a link (a project page, a chip's URL): it shows as a chip that
  // removes it, since the list has no project picker.
  let project = resolved.project;
  const projectChip = document.createElement("span");
  projectChip.className = "chip chip-filter";
  const projectName = document.createElement("span");
  const projectClear = document.createElement("button");
  projectClear.type = "button";
  projectClear.dataset.act = "clear-project";
  projectClear.setAttribute("aria-label", "Remove the project filter");
  projectClear.append(icon("x"));
  projectChip.append("Project: ", projectName, " ", projectClear);
  const showProject = (rows: RoomRow[]) => {
    projectChip.hidden = !project;
    projectName.textContent = rows.find((r) => r.project?.id === project)?.project?.title ?? project ?? "";
  };
  showProject([]);
  // The search box filters the loaded rows, as the need type does: no refetch, the closed view too.
  const search = document.createElement("input");
  search.type = "search";
  search.name = "q";
  search.className = "room-search";
  search.placeholder = "Search issue, title, repo, room";
  search.setAttribute("aria-label", "Search rooms");
  search.autocomplete = "off";
  search.spellcheck = false;
  search.value = initialQ;
  // The filters on the left, then the search, the refresh control, More, and New task, the
  // page's one primary act, at the row's end.
  tools.append(mine.label, needsMe.label, needTypeFilter, following.label, closed.label, repo, projectChip, search, notice);

  // The closed hint: rooms that ended are not gone, they are on the closed view.
  const hint = document.createElement("p");
  hint.className = "closed-hint";
  const hintText = document.createElement("span");
  const showClosed = document.createElement("button");
  showClosed.type = "button";
  showClosed.dataset.act = "show-closed";
  showClosed.textContent = "show closed";
  showClosed.onclick = () => closed.input.click();
  hint.append(hintText, " — ", showClosed);
  const ended = (n: number) => `${plural(n, "room")} ended in the last ${closedDays} days`;
  const showHint = () => {
    hint.hidden = closed.input.checked || closedN <= 0;
    hintText.textContent = ended(closedN);
  };
  showHint();

  // The table is rooms-table.ts's, rendered into main. A click on a sortable header sorts by it, a
  // second reverses, and the order is remembered in this browser (the auto-refresh's store, for tests).
  const store = refresh.store;
  let sort = readSort(store);
  const onSort = (next: RoomSort) => {
    sort = next;
    storeSort(sort, store);
    fill(latestRows);
  };
  const table = renderRoomsTable(main, { rows: [], sort, now: new Date(), onSort, label: "Rooms" });
  const tbody = table.tBodies[0];
  const columns = table.tHead!.rows[0].cells.length;
  const renderSkeletonRows = () => {
    const tr = document.createElement("tr");
    tr.className = "skeleton-row";
    const td = document.createElement("td");
    td.setAttribute("colspan", String(columns));
    const wrap = document.createElement("div");
    wrap.className = "skeleton";
    wrap.setAttribute("role", "status");
    wrap.setAttribute("aria-label", "Loading rooms");
    for (let i = 0; i < 3; i++) {
      const line = document.createElement("div");
      line.className = "sk-msg";
      wrap.append(line);
    }
    td.append(wrap);
    tr.append(td);
    tbody.replaceChildren(tr);
  };
  renderSkeletonRows();
  // fill renders rows, unless they would read as the table already does: a refresh that
  // changes nothing leaves the DOM, and so the focus, alone. A rebuild puts the focus back on
  // the same room's link. The tab's title counts the rooms that need you, for a background tab.
  let shown = "";
  let latestRows: RoomRow[] = [];
  const fill = (rows: RoomRow[]) => {
    latestRows = rows;
    showProject(rows);
    showHint();
    const needing = rows.filter((r) => (r.needsYou ?? 0) > 0).length;
    document.title = needing > 0 ? `(${needing}) Maku rooms` : "Maku rooms";
    const now = new Date();
    const chosenType = !needTypeFilter.hidden ? needTypeFilter.value : "";
    const visible = chosenType ? rows.filter((r) => rowNeedType(r) === chosenType) : rows;
    const query = search.value.trim();
    const sorted = sortRooms(visible.filter((r) => matchesQuery(r, query)), sort);
    const filtered = mine.input.checked || needsMe.input.checked || following.input.checked || !!chosenType || !!repo.value || !!project;
    const key = JSON.stringify([filtered, closed.input.checked, following.input.checked, chosenType, closedN, query, sort, project,
      sorted.map((r) => [rowCells(r, now), r.status, rowNeedType(r), r.project, r.author, r.following])]);
    if (key === shown) return;
    shown = key;
    // The table marks the header, rebuilds the rows and puts the focus back on the same room's link.
    renderRoomsTable(main, { rows: sorted, sort, now, onSort, label: "Rooms" });
    if (sorted.length > 0) return;
    // An empty table says why: a filter that leaves nothing, or no room at all.
    const td = cell("td", visible.length > 0 && query ? `No rooms match "${query}"`
      : closed.input.checked ? `No room closed in the last ${closedDays} days`
      : filtered ? "No rooms match" : closedN > 0 ? `No open rooms: ${ended(closedN)}, on the closed view` : "No rooms you can read yet");
    td.setAttribute("colspan", String(columns));
    const tr = document.createElement("tr");
    tr.append(td);
    tbody.replaceChildren(tr);
  };

  let seq = 0; // a slow answer to an older filter never overwrites a newer one
  let countFor = resolved.repo ?? ""; // the repository filter closedN counts for
  let into = ""; // the project ?into= names, until the form has read it
  const syncURL = () => {
    if (typeof history === "undefined" || typeof location === "undefined") return;
    const p = new URLSearchParams();
    if (closed.input.checked) p.set("closed", "1");
    else {
      if (mine.input.checked) p.set("mine", "1");
      if (needsMe.input.checked) p.set("needs_me", "1");
    }
    if (following.input.checked) p.set("following", "1");
    if (repo.value) p.set("repo", repo.value);
    if (project) p.set("project", project);
    const qv = search.value.trim();
    if (qv) p.set("q", qv);
    // The open form is part of the address: a reload, Back or a sign-in comes back to it.
    if (!taskForm.hidden) p.set("new", "1");
    if (into) p.set("into", into);
    const qs = p.toString();
    const next = qs ? `${location.pathname}?${qs}${location.hash}` : `${location.pathname}${location.hash}`;
    try { history.replaceState(null, "", next); } catch { /* non-browser or restricted origin */ }
  };
  // The project page's New task link lands here: ?new=1 opens the form, and into=<id> names the
  // project its issues are filed under, which the form's draft then keeps. into is not project,
  // which filters the list.
  if (params.get("new") === "1") {
    into = params.get("into") ?? "";
    addTask.click();
    if (into) void prefillTaskProject(taskForm, into, get).then((read) => {
      if (!read) return;
      into = "";
      syncURL();
    });
  }
  // refetch reads the list under the filters the page shows; it resolves whether it read one. The
  // closed view's own rows are its count; the default view asks for one only on a new repository.
  const refetch = async (): Promise<boolean> => {
    const mark = ++seq;
    notice.textContent = "";
    const repoNow = repo.value;
    const recount = !closed.input.checked && repoNow !== countFor;
    const rows = await fetchRooms({ mine: mine.input.checked, needsMe: needsMe.input.checked, following: following.input.checked,
      repo: repoNow || undefined, closed: closed.input.checked, closedCount: recount, project },
      (m, retry) => { if (mark === seq) notice.replaceChildren(retry ? renderFetchError(m, () => void refetch()) : m); });
    if (rows && mark === seq) {
      if (closed.input.checked) [closedN, countFor] = [rows.length, repoNow];
      else if (recount) [closedN, countFor] = [closedSeen ?? 0, repoNow];
      fill(rows);
    }
    return !!rows;
  };
  const autoRefresh = mountAutoRefresh(tools, refetch, refresh);
  tools.append(more, addTask);
  // click, not change: a checkbox's change event needs a connected element; click fires either way.
  mine.input.addEventListener("click", () => { syncURL(); void refetch(); });
  needsMe.input.addEventListener("click", () => { setAside(); syncURL(); void refetch(); });
  following.input.addEventListener("click", () => { syncURL(); void refetch(); });
  needTypeFilter.addEventListener("change", () => fill(latestRows));
  closed.input.addEventListener("click", () => { setAside(); syncURL(); void refetch(); });
  repo.addEventListener("change", () => { syncURL(); void refetch(); });
  projectClear.addEventListener("click", () => {
    project = undefined;
    countFor = "\n"; // no repository filter reads so: the next fetch counts the closed rooms again, without the project
    showProject(latestRows);
    syncURL();
    void refetch();
  });
  let typing: ReturnType<typeof setTimeout> | undefined;
  search.addEventListener("input", () => {
    clearTimeout(typing);
    typing = setTimeout(() => { syncURL(); fill(latestRows); }, searchDebounce);
  });
  search.addEventListener("keydown", (e) => {
    if (e.key !== "Escape" || !search.value) return;
    e.preventDefault();
    clearTimeout(typing);
    search.value = "";
    syncURL();
    fill(latestRows);
  });
  const slashHandler = (e: KeyboardEvent) => {
    if (!search.isConnected) {
      document.removeEventListener("keydown", slashHandler);
      return;
    }
    if (e.key !== "/" || e.ctrlKey || e.metaKey || e.altKey) return;
    const t = e.target;
    if (t instanceof HTMLElement && (["INPUT", "TEXTAREA", "SELECT"].includes(t.tagName) || t.isContentEditable)) return;
    e.preventDefault();
    search.focus();
  };
  document.addEventListener("keydown", slashHandler);

  main.append(tools, taskForm, form, hint, table, cliSetup(get));

  const first = await firstPromise;
  if (!first) {
    autoRefresh.stop();
    return;
  }
  closedN = resolved.closed ? first.length : closedSeen ?? 0;
  const discoveredRepos = uniqueRepositories([...first.map((r) => r.repository), resolved.repo]);
  syncRepoOptions(discoveredRepos);
  addTaskRepositories(taskForm, discoveredRepos);
  if (seq === 0) fill(first);
}

export const roomId = /^[a-z2-7]{8}$/;

// searchDebounce is how long the search box waits after a keystroke before it filters the rows.
export const searchDebounce = 150;

// inWindow is how far a box from left to right must slide to sit 8 px inside a window this wide; the
// left edge wins when the box is wider than the window.
export function inWindow(left: number, right: number, width: number, gap = 8): number {
  const dx = Math.min(0, width - gap - right);
  return left + dx < gap ? gap - left : dx;
}

// moreMenu is the filters row's secondary actions behind a "More" button, beside New task: for
// now one, Investigate with an agent, which opens the live-session form (open). The menu closes
// on a choice, Escape (focus back on the button) or a click elsewhere.
export function moreMenu(open: () => void): HTMLElement {
  const box = document.createElement("span");
  box.className = "more-menu";
  const btn = document.createElement("button");
  btn.type = "button";
  btn.dataset.act = "more";
  btn.setAttribute("aria-haspopup", "menu");
  btn.setAttribute("aria-expanded", "false");
  btn.setAttribute("aria-label", "More actions");
  const dots = document.createElement("span");
  dots.setAttribute("aria-hidden", "true");
  dots.textContent = "⋯";
  btn.append(dots, " More");
  const menu = document.createElement("div");
  menu.className = "more-items";
  menu.setAttribute("role", "menu");
  menu.hidden = true;
  const item = document.createElement("button");
  item.type = "button";
  item.setAttribute("role", "menuitem");
  item.dataset.act = "new-room";
  item.textContent = "Investigate with an agent";
  item.title = "A room you drive live in the sandbox, tied to no issue";
  item.setAttribute("aria-description", item.title);
  menu.append(item);
  const away = (e: Event) => { if (!box.contains(e.target as Node)) show(false); };
  // The menu hangs from the button's right edge. The toolbar wraps, so the button may sit at either
  // side of the window: the menu slides by what would leave it.
  const place = () => {
    menu.style.translate = "";
    const r = menu.getBoundingClientRect();
    const dx = inWindow(r.left, r.right, document.documentElement.clientWidth);
    if (dx) menu.style.translate = `${dx}px 0`;
  };
  const show = (on: boolean) => {
    menu.hidden = !on;
    btn.setAttribute("aria-expanded", String(on));
    if (on) {
      place();
      document.addEventListener("click", away);
      addEventListener("resize", place);
      item.focus();
    } else {
      document.removeEventListener("click", away);
      removeEventListener("resize", place);
    }
  };
  btn.onclick = () => show(menu.hidden);
  item.onclick = () => {
    show(false);
    open();
  };
  box.addEventListener("keydown", (e) => {
    if (e.key !== "Escape" || menu.hidden) return;
    e.preventDefault();
    show(false);
    btn.focus();
  });
  box.append(btn, menu);
  return box;
}

// installMaku downloads the maku release for this machine, checks it against the release's
// checksums and installs it: the broker's own release, or the latest when the broker is not a
// release build. The version lands in a pasted shell block: only a whole semver passes. macOS
// has shasum, not always sha256sum.
function installMaku(version?: string): string {
  const base = /^v\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$/.test(version ?? "")
    ? `https://github.com/Smana/maku/releases/download/${version}`
    : "https://github.com/Smana/maku/releases/latest/download";
  return [
    `os=$(uname -s | tr A-Z a-z); arch=$(uname -m); case $arch in x86_64) arch=amd64;; aarch64) arch=arm64;; esac`,
    `base=${base}`,
    `curl -fsSLO "$base/maku-$os-$arch" && curl -fsSLO "$base/maku.sha256"`,
    `command -v sha256sum >/dev/null && sum=sha256sum || sum="shasum -a 256"`,
    `grep " maku-$os-$arch$" maku.sha256 | $sum -c - && sudo install -m 0755 "maku-$os-$arch" /usr/local/bin/maku`,
  ].join("\n");
}

// continued is a command with each flag on its own line, continued with a backslash, so a
// long one reads at any width and still pastes and runs as is. One flag stays on its line.
function continued(cmd: string, flags: [string, string][]): string {
  const parts = flags.map(([f, v]) => `${f} ${v}`);
  return parts.length > 1 ? [cmd, ...parts.map((p) => `  ${p}`)].join(" \\\n") : [cmd, ...parts].join(" ");
}

// A setup step: its title, its command, and a muted note before or after it. A note is
// text and inline code, never markup.
interface SetupStep { title: string; code: string; before?: (string | { code: string })[]; after?: (string | { code: string })[] }

// agentSteps is one step per coding agent that connects without a maku binary.
function agentSteps(c: { mcpURL?: string; mcpClientID?: string }): SetupStep[] {
  if (!c.mcpURL || !c.mcpClientID) return [];
  const opencode = JSON.stringify({ mcp: { servers: { maku: { type: "remote", url: c.mcpURL,
    oauth: { client_id: c.mcpClientID, callback_port: 8976, redirect_uri: "http://127.0.0.1:8976/callback" } } } } }, null, 2);
  return [
    { title: "Claude Code, no install",
      code: `claude mcp add --transport http --client-id ${c.mcpClientID} --callback-port 8976 maku ${c.mcpURL} \\\n  && claude mcp login maku`,
      after: ["Your browser opens to sign in. Approvals stay on this page."] },
    { title: "OpenCode, no install", code: opencode,
      before: ["Merge into opencode.jsonc, then run ", { code: "opencode mcp auth maku" }] },
  ];
}

// setupSteps is what the fold shows for GET /api/roomctl's answer: a local broker's own
// steps, an OIDC broker's three, or, with no maku client, nothing.
function setupSteps(c: { url?: string; issuer?: string; clientID?: string; projectID?: string; version?: string; humanMode?: string; mcpURL?: string; mcpClientID?: string }): SetupStep[] | undefined {
  const direct = agentSteps(c);
  const installStep: SetupStep = {
    title: "Install", code: installMaku(c.version),
    before: ["linux and macOS · amd64 and arm64 · checked against the release's sha256"],
  };
  if (c.humanMode === "local") {
    return [installStep,
      { title: "Point it at this broker", code: continued("maku configure", [["--url", `${c.url}`]]) },
      { title: "Start a run", code: continued("maku run", [["--repo", "<owner/name>"], ["--task", "'<what the run should do>'"]]) }];
  }
  if (!c.clientID) return direct.length > 0 ? direct : undefined;
  return [...direct, installStep,
    { title: "Point it at this broker", code: continued("maku configure",
      [["--url", `${c.url}`], ["--issuer", `${c.issuer}`], ["--client-id", c.clientID], ["--project-id", `${c.projectID}`]]) },
    { title: "Sign in", code: "maku login",
      after: ["Then: ", { code: "maku status" }, " · ", { code: "maku mcp" }, " for your agent's tools"] }];
}

// copiedFor is how long a Copy button says Copied before it reverts.
const copiedFor = 1500;

function note(parts: (string | { code: string })[]): HTMLElement {
  const p = document.createElement("p");
  p.className = "cli-note";
  p.append(...parts.map((x) => {
    if (typeof x === "string") return x;
    const c = document.createElement("code");
    c.textContent = x.code;
    return c;
  }));
  return p;
}

// stepItem renders one step: the command in its block, with a Copy button that writes the
// block's exact text. The label says Copied only once the clipboard took it; with no
// clipboard (an insecure origin) or a refused write it stays Copy, and the reader selects.
function stepItem(step: SetupStep, n: number, live: HTMLElement): HTMLLIElement {
  const li = document.createElement("li");
  li.className = "cli-step";
  const title = document.createElement("h3");
  title.className = "cli-step-title";
  title.id = `cli-step-${n}`;
  title.textContent = step.title;
  const pre = document.createElement("pre");
  pre.textContent = step.code;
  const copy = document.createElement("button");
  copy.type = "button";
  copy.className = "cli-copy";
  copy.textContent = "Copy";
  copy.setAttribute("aria-describedby", title.id);
  let revert: ReturnType<typeof setTimeout> | undefined;
  copy.onclick = () => {
    const write = navigator.clipboard?.writeText(step.code);
    write?.then(() => {
      clearTimeout(revert);
      copy.textContent = "Copied ✓";
      live.textContent = `Copied: ${step.title}`;
      revert = setTimeout(() => {
        copy.textContent = "Copy";
        if (live.textContent === `Copied: ${step.title}`) live.textContent = "";
      }, copiedFor);
    }, () => {});
  };
  const block = document.createElement("div");
  block.className = "cli-code";
  block.append(copy, pre); // the button floats top-right: the command's lines flow past it
  li.append(title);
  if (step.before) li.append(note(step.before));
  li.append(block);
  if (step.after) li.append(note(step.after));
  return li;
}

// cliSetup is the CLI setup view: maku's install, its configure line for this broker,
// then signing in (or, on a local broker, a first run), as numbered steps each with its
// own Copy button, read from GET /api/roomctl the first time it opens.
export function cliSetup(get: typeof fetch = fetch): HTMLDetailsElement {
  const d = document.createElement("details");
  d.className = "cli-setup";
  const summary = document.createElement("summary");
  summary.textContent = "Use maku from your terminal";
  const card = document.createElement("div");
  card.className = "cli-card";
  const live = document.createElement("span");
  live.className = "cli-live";
  live.setAttribute("role", "status");
  live.setAttribute("aria-live", "polite");
  d.append(summary, card, live);
  const say = (msg: string) => {
    const p = document.createElement("p");
    p.className = "cli-message";
    p.textContent = msg;
    card.replaceChildren(p);
  };
  let asked = false;
  d.addEventListener("toggle", async () => {
    if (!d.open || asked) return;
    asked = true;
    try {
      const r = await api("/api/roomctl", {}, get);
      const c = (await r.json()) as Parameters<typeof setupSteps>[0];
      const steps = r.ok ? setupSteps(c) : undefined;
      if (!steps) return say("maku is not set up on this broker: it has no maku client.");
      const ol = document.createElement("ol");
      ol.className = "cli-steps";
      ol.append(...steps.map((s, i) => stepItem(s, i + 1, live)));
      card.replaceChildren(ol);
    } catch (err) {
      asked = false;
      if (!(err instanceof SignInRequired)) say(`CLI setup unavailable: ${err instanceof Error ? err.message : String(err)}`);
    }
  });
  return d;
}

// Why POST /api/rooms refused (docs/reference/api.md).
const createErrors: Record<number, string> = {
  400: "That data class or repository is not accepted (repository is owner/name).",
  404: "You cannot read that repository on GitHub, or it does not exist.",
  409: "A room with that id already exists. Retry.",
  429: "Too many actions at once. Wait a moment and retry.",
  500: "The broker could not create the room: see its logs.",
  503: "Rooms cannot be created right now, or your GitHub access cannot be checked. Retry.",
};

// newRoomForm creates a room owned and driven by the caller, then opens it.
export function newRoomForm(get: typeof fetch = fetch): HTMLFormElement {
  const form = document.createElement("form");
  form.className = "new-room";
  const dataClass = document.createElement("select");
  dataClass.name = "dataClass";
  dataClass.setAttribute("aria-label", "data class");
  dataClass.required = true;
  // No default, least of all public: the class outlives every choice made after it (R11).
  const choose = document.createElement("option");
  choose.value = "";
  choose.textContent = "choose a data class";
  choose.disabled = choose.defaultSelected = true;
  dataClass.append(choose);
  for (const v of ["internal", "public"]) {
    const o = document.createElement("option");
    o.value = o.textContent = v;
    dataClass.append(o);
  }
  const repository = document.createElement("input");
  repository.name = "repository";
  repository.placeholder = "owner/name";
  repository.setAttribute("aria-label", "repository, owner/name");
  repository.spellcheck = false;
  repository.autocomplete = "off";
  // D7: who can read the repository on GitHub can read the room, so a room names one.
  repository.required = true;
  const submit = document.createElement("button");
  submit.type = "submit";
  submit.textContent = "New room";
  const notice = document.createElement("span");
  notice.className = "notice";
  notice.setAttribute("role", "status");
  notice.setAttribute("aria-live", "polite");
  const hint = document.createElement("small");
  hint.className = "hint";
  hint.id = "data-class-hint";
  hint.textContent = "The data class cannot change once the room exists. It sets the model route, the tools and the egress " +
    "its runs get; it does not change who can read the room. The repository does: anyone who can read it on GitHub can.";
  dataClass.setAttribute("aria-describedby", hint.id);
  repository.setAttribute("aria-describedby", hint.id);
  // What this room is for, first: New task stays the way to ask the factory for work.
  const lead = document.createElement("p");
  lead.className = "new-room-lead";
  lead.textContent = "Investigate with an agent: a room you drive live in the sandbox, tied to no issue. " +
    "Explore or investigate with cluster tools before filing a task.";
  form.setAttribute("aria-label", "Investigate with an agent");
  form.append(lead, dataClass, repository, submit, notice, hint);
  form.onsubmit = async (e) => {
    e.preventDefault();
    if (submit.disabled) return;
    if (!dataClass.value) { // required stops a click; this stops any other submit
      notice.textContent = "Choose a data class first.";
      return;
    }
    if (!repository.value.trim()) {
      notice.textContent = "Name the room's repository first (owner/name).";
      return;
    }
    const body = { dataClass: dataClass.value, repository: repository.value.trim() };
    notice.textContent = "";
    try {
      const r = await busy(submit, "Creating…", () => api("/api/rooms", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) }, get));
      if (r.status !== 201) {
        notice.textContent = createErrors[r.status] ?? `The room was not created: ${r.status}`;
        return;
      }
      const { id } = (await r.json()) as { id?: unknown };
      if (typeof id !== "string" || !roomId.test(id)) {
        notice.textContent = "The broker answered an unexpected room id.";
        return;
      }
      nav.go(`/r/${id}`);
    } catch (err) {
      if (!(err instanceof SignInRequired)) notice.textContent = `The room was not created: ${err instanceof Error ? err.message : String(err)}`;
    }
  };
  return form;
}
