// SPDX-License-Identifier: Apache-2.0

// The Projects view: the index of the maku projects the viewer may read (/projects) and one
// project's page (/projects/{id}), both on the shared shell. A project is a GitHub umbrella issue
// and its sub-issues as the broker filtered them for this viewer: the pages group and report, and
// start nothing. Titles come from GitHub and are set as text, never as markup.

import { copyButton } from "./copy";
import { fetchInstall } from "./install-banner";
import { keepPlace } from "./keep";
import { readQuery, syncQuery } from "./query";
import { outLink } from "./links";
import { plural, usd } from "./format";
import { api, SignInRequired } from "./api";
import { mountAutoRefresh, type AutoRefreshOptions } from "./autorefresh";
import { el } from "./controls";
import { INTROS } from "./intros";
import { emptyState, loadingSkeleton, renderFetchError } from "./states";
import { authorChip, cell, statusCell, type RowStatus } from "./rooms-table";
import { mountShell, tabTitle } from "./shell";
import { mountFollowButton } from "./subscription";
import { ago } from "./summary";
import type { ThemeController } from "./theme";

export interface ProjectProgress { done: number; total: number }

// One row of GET /api/projects (docs/reference/api.md): the counts cover the members the viewer sees.
export interface ProjectRow {
  id: string; title: string; url: string; repository: string; issue: number; state: string;
  repositories: number; progress: ProjectProgress; needsYou: number; open: number; following?: boolean;
}

export interface ProjectPullRequest { repository: string; number: number; state: string; url: string }

// A member of a project: room is its newest task's room, status that room's status line (absent
// once the room is gone), project the id of a nested project when the member is itself an umbrella.
export interface ProjectMember {
  issue: number; title: string; url: string; state: string; room?: string; author?: string; status?: RowStatus; needsYou: boolean;
  pullRequests?: ProjectPullRequest[]; costMicroUSD: number; project?: string;
}

export interface ProjectGroup { repository: string; members: ProjectMember[] }

// project/v1, GET /api/projects/{id}. costMicroUSD is absent while restricted is above zero.
export interface ProjectView {
  schema: "project/v1"; id: string; title: string; url: string; repository: string; issue: number; state: string;
  closedAt?: string; observedAt?: string; progress: ProjectProgress; needsYou: number; costMicroUSD?: number;
  restricted: number; unserved: number; truncated: number; following?: boolean; groups: ProjectGroup[];
}

// A project's id, as the broker names it.
export const projectId = /^[a-z2-7]{8}$/;

// The factory syncs a project every minute by default, and rewrites an unchanged one every second
// pass (phase 1): only past three periods does the page say its age.
export const STALE_MS = 180_000;

// projectRoute reads a path of the Projects view: {} for the index, {id} for a project's page
// (any single segment: the page itself says when it is no project), null for any other path.
export function projectRoute(pathname: string): { id?: string } | null {
  if (pathname === "/projects") return {};
  const m = pathname.match(/^\/projects\/([^/]+)$/);
  return m ? { id: m[1] } : null;
}

// progressWords is the closed members over the visible ones, in words: no bar to misread.
export function progressWords(p: ProjectProgress): string {
  return `${p.done} of ${p.total}`;
}

// syncedWords is when the factory last read the project from GitHub; empty before the first time.
export function syncedWords(observedAt: string | undefined, nowMs: number): string {
  return observedAt && !isNaN(Date.parse(observedAt)) ? `Last synced ${ago(observedAt, nowMs)}` : "";
}

// staleWords is the note above the members when the data is old; empty while it is fresh. It holds no
// age, so that it is read aloud once and not at every refresh.
export function staleWords(observedAt: string | undefined, nowMs: number): string {
  if (!observedAt) return "The factory has not synced this project yet.";
  const t = Date.parse(observedAt);
  if (isNaN(t) || nowMs - t <= STALE_MS) return "";
  return "The factory has stopped refreshing this project: what follows may be out of date.";
}

const INDEX_COLUMNS = ["Project", "Repositories", "Progress", "Needs you", "Open"];

// labelCells names each cell after the first by its column, for the phone's stacked rows (app.css).
function labelCells(tr: HTMLTableRowElement, columns: string[]): HTMLTableRowElement {
  [...tr.cells].forEach((td, i) => { if (i > 0 && !td.classList.contains("status")) td.dataset.label = columns[i]; });
  return tr;
}

function indexRow(row: ProjectRow): HTMLTableRowElement {
  // The link is stretched over its row in CSS (.task-link::after), as a room's is.
  const name = cell("td", el("a", { className: "task-link", href: `/projects/${encodeURIComponent(row.id)}`, textContent: row.title }));
  if (row.state === "closed") name.append(" ", el("span", { className: "chip chip-phase", textContent: "Closed" }));
  name.append(" ", el("span", { className: "project-issue", textContent: `${row.repository}#${row.issue}` }));
  const needs = cell("td");
  if (row.needsYou > 0) needs.append(el("span", { className: "needs-pill", textContent: String(row.needsYou), title: plural(row.needsYou, "needs you", "need you") }));
  const tr = el("tr", { className: "room-row" });
  tr.dataset.keep = row.id;
  tr.append(name, cell("td", String(row.repositories)), cell("td", progressWords(row.progress)), needs, cell("td", String(row.open)));
  return labelCells(tr, INDEX_COLUMNS);
}

// noProjects says what a project is for and how to make one, with the label to copy when the factory names it.
function noProjects(withClosed: boolean, label: string): HTMLElement {
  const steps = el("div", { className: "projects-make" });
  const how = el("p");
  how.append("Put ", ...(label ? ["the label ", el("code", { textContent: label }), " "] : ["the project label "]),
    "on a GitHub issue, then add the work under it as sub-issues.");
  steps.append(how);
  if (label) steps.append(copyButton("Copy the label", label));
  return emptyState({
    title: withClosed ? "No projects yet" : "No open projects",
    body: "A project gathers the tasks under one GitHub issue, across repositories: how many are done, which need you, and what they cost.",
    action: steps,
  });
}

// mountProjects renders /projects: one table of the projects the viewer may read, the open ones
// unless the Closed toggle (bound to ?closed=1) asks for the closed too. It refreshes on its own,
// as the room list does; refresh carries that control's clock and storage, for tests. A list that
// cannot be read says why beside the toggle and keeps the last rows.
export async function mountProjects(app: HTMLElement, get: typeof fetch = fetch, theme?: ThemeController,
  refresh: AutoRefreshOptions = {}): Promise<void> {
  const shell = mountShell(app, { section: "projects", title: "Projects", intro: INTROS.projects, get, theme });
  const closed = el("input", { type: "checkbox", name: "closed", checked: readQuery("closed") === "1" });
  const closedLabel = el("label");
  closedLabel.append(closed, " Closed");
  const notice = el("span", { className: "notice" });
  notice.setAttribute("role", "status");
  notice.setAttribute("aria-live", "polite");
  const tools = el("div", { className: "list-tools" });
  tools.append(closedLabel, notice);

  const table = el("table", { className: "rooms project-table project-index" });
  table.setAttribute("aria-label", "Projects");
  const head = document.createElement("tr");
  head.append(...INDEX_COLUMNS.map((h) => cell("th", h)));
  const thead = document.createElement("thead");
  thead.append(head);
  const tbody = document.createElement("tbody");
  table.append(thead, tbody);
  // With nothing to list, what a project gives and how to make one take the table's place.
  const none = el("div", { hidden: true });
  shell.main.append(tools, table, none);
  let label = "";
  const showNone = (rows: ProjectRow[]) => {
    const empty = rows.length === 0;
    table.hidden = empty;
    none.hidden = !empty;
    const auto = tools.querySelector<HTMLElement>(".refresh");
    if (auto) auto.hidden = empty; // it still looks for a first project, there is only nothing to pace
    none.replaceChildren(...(empty ? [noProjects(closed.checked, label)] : []));
  };

  // fill leaves the DOM, and so the focus, alone when a refresh changes nothing.
  let shown = "";
  const fill = (rows: ProjectRow[]) => {
    const key = JSON.stringify([closed.checked, rows]);
    if (key === shown) return;
    shown = key;
    keepPlace(tbody, () => tbody.replaceChildren(...rows.map(indexRow)));
    showNone(rows);
  };

  let seq = 0; // a slow answer to the other toggle state never overwrites a newer one
  const refetch = async (): Promise<boolean> => {
    const mark = ++seq;
    try {
      const r = await api(closed.checked ? "/api/projects?closed=1" : "/api/projects", {}, get);
      if (!r.ok) {
        if (mark === seq) notice.replaceChildren(renderFetchError(`The project list is unavailable (${r.status}).`, () => void refetch()));
        return false;
      }
      const rows = (await r.json()) as ProjectRow[];
      if (mark === seq) {
        notice.textContent = "";
        fill(rows);
      }
      return true;
    } catch (e) {
      if (mark === seq) {
        notice.replaceChildren(e instanceof SignInRequired ? "Signed out."
          : renderFetchError(`The project list is unavailable: ${e instanceof Error ? e.message : String(e)}`, () => void refetch()));
      }
      return false;
    }
  };
  // click, not change: a checkbox's change event needs a connected element; click fires either way.
  closed.addEventListener("click", () => {
    syncQuery({ closed: closed.checked ? "1" : "" });
    void refetch();
  });
  mountAutoRefresh(tools, refetch, refresh);
  void fetchInstall(get).then((info) => {
    label = info?.environment?.factory?.projectsLabel ?? "";
    if (label && !none.hidden) none.replaceChildren(noProjects(closed.checked, label));
  });
  await refetch();
}

// footerWords is the line below the groups: the members the viewer cannot see, those outside this
// factory and those beyond the cap. Empty when all three are zero.
function footerWords(v: ProjectView): string {
  const parts: string[] = [];
  if (v.restricted > 0) parts.push(`${plural(v.restricted, "member", "members")} you cannot see (the cost total is withheld)`);
  if (v.unserved > 0) parts.push(plural(v.unserved, "member in a repository this factory does not serve", "members in repositories this factory does not serve"));
  if (v.truncated > 0) parts.push(`${plural(v.truncated, "member", "members")} beyond the 100 shown`);
  return parts.join(" · ");
}

const MEMBER_COLUMNS = ["Issue", "Status", "Pull requests", "Cost"];

function memberRow(m: ProjectMember, repository: string): HTMLTableRowElement {
  const text = [`#${m.issue}`, m.title].filter(Boolean).join(" ");
  const tr = document.createElement("tr");
  tr.dataset.keep = `${repository}#${m.issue}`;
  const name = cell("td");
  // A nested project opens its own page and a member with a task its room, through the row's
  // stretched link; any other member is the issue on GitHub.
  const inside = m.project ? `/projects/${encodeURIComponent(m.project)}` : m.room ? `/r/${encodeURIComponent(m.room)}` : "";
  if (inside) {
    tr.className = "room-row";
    name.append(el("a", { className: "task-link", href: inside, textContent: text }));
  } else {
    name.append(outLink(text, m.url));
  }
  if (m.needsYou) name.append(" ", el("span", { className: "needs-pill", textContent: "Needs you" }));
  const by = authorChip(m.author);
  if (by) name.append(" ", by);
  const prs = cell("td");
  const links = el("span", { className: "pr-links" });
  for (const pr of m.pullRequests ?? []) {
    const one = el("span", { className: "pr-link" });
    one.append(outLink(pr.repository === repository ? `#${pr.number}` : `${pr.repository}#${pr.number}`, pr.url), " ",
      el("span", { className: "pr-state", textContent: pr.state }));
    links.append(one);
  }
  if (links.childElementCount > 0) prs.append(links);
  // The room's status line when it has one, else the issue's own state as a chip.
  tr.append(name, statusCell(m.status, m.state === "closed" ? "Closed" : "Open"), prs, cell("td", m.costMicroUSD > 0 ? usd(m.costMicroUSD) : "—"));
  return labelCells(tr, MEMBER_COLUMNS);
}

function groupSection(g: ProjectGroup): HTMLElement {
  const table = el("table", { className: "rooms project-table project-members" });
  table.setAttribute("aria-label", `Members in ${g.repository}`);
  const head = document.createElement("tr");
  head.append(...MEMBER_COLUMNS.map((h) => cell("th", h)));
  const thead = document.createElement("thead");
  thead.append(head);
  const tbody = document.createElement("tbody");
  tbody.append(...g.members.map((m) => memberRow(m, g.repository)));
  table.append(thead, tbody);
  const section = el("section", { className: "project-group" });
  section.append(el("h2", { textContent: g.repository }), table);
  return section;
}

// projectBody is the page under its header: the totals, one section per repository, and the counts of
// what is not listed.
function projectBody(v: ProjectView): Node[] {
  const summary = el("p", { className: "project-summary" });
  summary.append(el("span", { className: "project-progress", textContent: `${progressWords(v.progress)} done` }));
  if (v.needsYou > 0) summary.append(el("span", { className: "needs-pill", textContent: plural(v.needsYou, "needs you", "need you") }));
  if (v.costMicroUSD !== undefined) {
    const cost = el("span", { className: "project-cost" });
    cost.append(el("span", { className: "fact-label", textContent: "Cost" }), ` ${usd(v.costMicroUSD)}`);
    summary.append(cost);
  }
  if (v.state === "closed") summary.append(el("span", { className: "chip", textContent: "Closed" }));
  const umbrella = el("span", { className: "project-umbrella" });
  umbrella.append(outLink(`${v.repository}#${v.issue}`, v.url));
  summary.append(umbrella);
  const out: Node[] = [summary];
  if (v.groups.length === 0) {
    out.push(el("p", { className: "project-empty", textContent: "No members you can see yet. Add sub-issues to the umbrella issue on GitHub." }));
  }
  out.push(...v.groups.map(groupSection));
  const foot = footerWords(v);
  if (foot) out.push(el("p", { className: "project-footer", textContent: foot }));
  return out;
}

// mountProject renders /projects/{id}: the shell with a breadcrumb back to the index, the totals,
// and the members grouped by repository. The project is read before the shell is mounted, so the
// header carries its title from the first paint. A project that is missing, or that the viewer may
// not read, is one message; one that cannot be read is an error beside Retry. It refreshes on its
// own (refresh carries that control's clock and storage, and now the page's clock, for tests).
export async function mountProject(app: HTMLElement, id: string, get: typeof fetch = fetch, theme?: ThemeController,
  refresh: AutoRefreshOptions = {}, now: () => number = Date.now): Promise<void> {
  type Read = { view: ProjectView } | { missing: true } | { error: string };
  const read = async (): Promise<Read> => {
    if (!projectId.test(id)) return { missing: true };
    try {
      const r = await api(`/api/projects/${encodeURIComponent(id)}`, {}, get);
      if (r.status === 404) return { missing: true };
      if (!r.ok) return { error: `This project is unavailable (${r.status}).` };
      return { view: (await r.json()) as ProjectView };
    } catch (e) {
      return { error: e instanceof SignInRequired ? "Signed out." : `This project is unavailable: ${e instanceof Error ? e.message : String(e)}` };
    }
  };
  // The shell first: the header and the way back are there while the project is read.
  const shell = mountShell(app, { section: "projects", title: "Project", crumbs: [{ label: "Projects", href: "/projects" }, { label: "Project" }], intro: INTROS.projects, get, theme });
  shell.main.append(loadingSkeleton("Loading the project"));
  const first = await read();
  if (!shell.main.isConnected && app.isConnected) return; // another page took its place
  shell.main.replaceChildren();
  if ("missing" in first) {
    shell.main.append(emptyState({ title: "No such project", body: "It does not exist, or you cannot read its repository.",
      action: el("a", { href: "/projects", textContent: "All projects" }) }));
    return;
  }
  if ("error" in first) {
    shell.main.append(renderFetchError(first.error, () => void mountProject(app, id, get, theme, refresh, now)));
    return;
  }
  const notice = el("span", { className: "notice" });
  notice.setAttribute("role", "status");
  notice.setAttribute("aria-live", "polite");
  const tools = el("div", { className: "list-tools" });
  const follow = mountFollowButton({
    kind: "project",
    id,
    initial: first.view.following,
    get,
    onError: (msg) => { notice.textContent = msg; },
    onClearError: () => { notice.textContent = ""; },
  });
  // New task files into this project: the Rooms page's form, opened with the project named.
  const newTask = el("a", { className: "project-new-task", textContent: "New task", href: `/?new=1&into=${encodeURIComponent(id)}` });
  newTask.dataset.act = "new-task";
  tools.append(follow.button, newTask, notice);
  const body = el("div", { className: "project" });
  // The age moves at every refresh, so it is a line of its own: it changes alone, and is not read aloud.
  const synced = el("p", { className: "project-synced" });
  const stale = el("p", { className: "project-stale" });
  stale.setAttribute("role", "status");
  shell.main.append(tools, synced, stale, body);
  const h1 = shell.header.querySelector("h1");
  const crumb = shell.header.querySelector('.breadcrumb [aria-current="page"]');
  // paint leaves the DOM, and so the focus, alone when a refresh changes nothing.
  let shown = "";
  const paint = (v: ProjectView, followEpoch?: number) => {
    document.title = tabTitle(v.title);
    if (h1) h1.textContent = v.title;
    if (crumb) crumb.textContent = v.title;
    newTask.hidden = v.state !== "open"; // a closed project takes no new work
    follow.set(Boolean(v.following), followEpoch !== undefined ? { ifEpoch: followEpoch } : undefined);
    const at = now();
    const words = [syncedWords(v.observedAt, at), staleWords(v.observedAt, at)];
    if (synced.textContent !== words[0]) synced.textContent = words[0];
    if (stale.textContent !== words[1]) stale.textContent = words[1];
    const key = JSON.stringify({ ...v, observedAt: undefined });
    if (key === shown) return;
    shown = key;
    keepPlace(body, () => body.replaceChildren(...projectBody(v)));
  };
  paint(first.view);
  mountAutoRefresh(tools, async () => {
    const followEpoch = follow.epoch();
    const next = await read();
    if ("view" in next) {
      notice.textContent = "";
      paint(next.view, followEpoch);
      return true;
    }
    notice.textContent = "missing" in next ? "This project is gone, or you can no longer read it." : next.error;
    return false;
  }, refresh);
}
