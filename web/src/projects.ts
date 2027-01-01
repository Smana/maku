// SPDX-License-Identifier: Apache-2.0

// The Projects view: the index of the maku projects the viewer may read (/projects) and one
// project's page (/projects/{id}), both on the shared shell. A project is a GitHub umbrella issue
// and its sub-issues as the broker filtered them for this viewer, by step. What a person decides
// about it (Start, the amount, a pause) is in project-start.ts. Titles come from GitHub and are set
// as text, never as markup.

import { copyButton } from "./copy";
import { fetchInstall } from "./install-banner";
import { keepPlace } from "./keep";
import { readQuery, syncQuery } from "./query";
import { outLink } from "./links";
import { plural, usd } from "./format";
import { api, SignInRequired } from "./api";
import { mountAutoRefresh, type AutoRefreshOptions } from "./autorefresh";
import { el } from "./controls";
import { icon } from "./icons";
import { INTROS } from "./intros";
import { amountNeed, amountPart, control, note, projectPresses, unstarted, whoPauses, type ProjectAmount, type ProjectPresses, type ProjectStart } from "./project-start";
import { emptyState, loadingSkeleton, renderFetchError } from "./states";
import { cardLink } from "./rooms-list";
import { authorChip, cell, statusLineOf, type RowStatus } from "./rooms-table";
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

// What a member needs from the viewer: the card in room it leads to, and the broker's words for the act.
export interface ProjectNeed { room: string; kind: string; id: string; label: string; text: string }

// A member of a project: status says where it stands and reason is the same as one closed word, which
// picks its look. room is its newest task's room, waitedBy how many issues wait for it, project the id
// of a nested project when the member is itself an umbrella.
export interface ProjectMember {
  repository: string; issue: number; title: string; url: string; state: string; room?: string; author?: string;
  status: RowStatus; reason: string; needsYou: boolean; need?: ProjectNeed; waitedBy?: number;
  pullRequests?: ProjectPullRequest[]; costMicroUSD: number; project?: string;
}

// What another repository has to release before a step: a person makes the version. title and text say how far it
// is, in one sentence; need is what it asks of a viewer who can make it. Once there is a version, title and need
// start with the repository's name and the version (see withRuns).
export interface ProjectRelease {
  repository: string; state: "waiting" | "unseen" | "running" | "failed" | "passed" | "done"; title: string; text: string;
  waitedBy?: number; need?: string;
}

// One step: issues that wait for nothing but earlier steps, and for the releases that come before it. restricted
// counts those the viewer cannot see.
export interface ProjectStep { number: number; state: "done" | "now" | "later"; releases?: ProjectRelease[]; members: ProjectMember[]; restricted?: number }

// project/v1, GET /api/projects/{id}. costMicroUSD is absent while restricted is above zero. amount is there once
// people started the project, pending counts the issues a Start approved and no work has begun on, start is what the
// next one would cover, notStarted the issues it is for once the project runs, and mayControl whether the viewer may
// pause it, add to its amount and stop it.
export interface ProjectView {
  schema: "project/v1"; id: string; title: string; url: string; repository: string; issue: number; state: string;
  closedAt?: string; observedAt?: string; progress: ProjectProgress; needsYou: number; costMicroUSD?: number;
  restricted: number; unserved: number; truncated: number; following?: boolean;
  amount?: ProjectAmount; paused?: { by: string; at: string }; pending?: number; start?: ProjectStart; mayControl?: boolean;
  steps: ProjectStep[]; notStarted?: ProjectMember[];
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

// progressWords is the finished members over the visible ones, in words: no bar to misread.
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
  if (row.needsYou > 0) {
    const pill = el("span", { className: "needs-pill", title: plural(row.needsYou, "needs you", "need you") });
    pill.append(String(row.needsYou), el("span", { className: "sr-only", textContent: row.needsYou === 1 ? " needs you" : " need you" }));
    needs.append(pill);
  }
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

  const table = el("table", { className: "rooms project-table project-index", hidden: true });
  table.setAttribute("aria-label", "Projects");
  const head = document.createElement("tr");
  head.append(...INDEX_COLUMNS.map((h) => cell("th", h)));
  const thead = document.createElement("thead");
  thead.append(head);
  const tbody = document.createElement("tbody");
  table.append(thead, tbody);
  // With nothing to list, what a project gives and how to make one take the table's place.
  const none = el("div", { hidden: true });
  const skeleton = loadingSkeleton("Loading projects…");
  shell.main.append(tools, skeleton, table, none);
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
        if (mark === seq) {
          skeleton.remove();
          notice.replaceChildren(renderFetchError(`The project list is unavailable (${r.status}).`, () => void refetch()));
        }
        return false;
      }
      const rows = (await r.json()) as ProjectRow[];
      if (mark === seq) {
        skeleton.remove();
        notice.textContent = "";
        fill(rows);
      }
      return true;
    } catch (e) {
      if (mark === seq) {
        skeleton.remove();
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

// footerWords is the line below the steps: who may pause the project, when the viewer may not, then the
// members they cannot see, those outside this factory and those beyond the cap. Empty with none of it.
function footerWords(v: ProjectView): string {
  const parts = [whoPauses(v)].filter(Boolean);
  if (v.restricted > 0) parts.push(`${plural(v.restricted, "member", "members")} you cannot see${v.amount ? "" : " (the cost total is withheld)"}`);
  if (v.unserved > 0) parts.push(plural(v.unserved, "member in a repository this factory does not serve", "members in repositories this factory does not serve"));
  if (v.truncated > 0) parts.push(`${plural(v.truncated, "member", "members")} beyond the 100 shown`);
  return parts.join(" · ");
}

// repoIn is a repository's name for someone reading about home: without the owner when they share it.
export function repoIn(home: string, repository: string): string {
  const [owner, name] = repository.split("/");
  return owner.toLowerCase() === home.split("/")[0].toLowerCase() ? name : repository;
}

const keyOf = (m: ProjectMember): string => `${m.repository}#${m.issue}`;
// dotted joins facts on one line; the dot stays with the fact before it, so no line starts with one.
export const dotted = (...facts: (string | false)[]): string => facts.filter(Boolean).join("\u00a0· ");

const nameOf = (m: ProjectMember, home: string): string => `${repoIn(home, m.repository)}#${m.issue}`;
const issueLink = (m: ProjectMember, home: string): Node => outLink(nameOf(m, home), m.url, "project-ref");

// issueTitle leads to the issue's own project, else to its task's room, from anywhere on its card or line
// (.task-link); an issue with neither is text.
function issueTitle(m: ProjectMember): HTMLElement {
  const href = m.project ? `/projects/${encodeURIComponent(m.project)}` : m.room ? `/r/${encodeURIComponent(m.room)}` : "";
  const textContent = m.title || `#${m.issue}`;
  return href ? el("a", { className: "project-title task-link", href, textContent }) : el("span", { className: "project-title", textContent });
}

// What waits for its turn, and for nobody, draws an hourglass and has no fill (data-held): the clock is for what
// waits for a person.
const HELD = ["paused", "circle", "hidden", "blocked", "release", "amount", "tomorrow", "next"];

// memberCard is one issue. quiet leaves out where it stands, when the heading above says so.
function memberCard(m: ProjectMember, home: string, quiet = false): HTMLLIElement {
  const li = el("li", { className: "project-card" });
  li.dataset.keep = keyOf(m);
  li.dataset.reason = m.reason;
  li.toggleAttribute("data-held", HELD.includes(m.reason));
  li.append(issueLink(m, home));
  if (m.costMicroUSD > 0) li.append(el("span", { className: "project-card-cost", textContent: usd(m.costMicroUSD) }));
  const status = statusLineOf(m.status, "");
  if (HELD.includes(m.reason)) status.querySelector(".row-status-icon")?.replaceChildren(icon("hourglass"));
  li.append(issueTitle(m), ...(quiet ? [] : [status]));
  const more = el("p", { className: "project-card-more" });
  const by = authorChip(m.author);
  if (by) more.append(by);
  for (const pr of m.pullRequests ?? []) {
    const one = el("span", { className: "pr-link" });
    const repo = pr.repository === m.repository ? "" : repoIn(m.repository, pr.repository);
    one.append(outLink(`${repo}#${pr.number}`, pr.url), " ", el("span", { className: "pr-state", textContent: pr.state }));
    more.append(one);
  }
  if (more.childElementCount > 0) li.append(more);
  return li;
}

function finishedLine(m: ProjectMember, home: string): HTMLElement {
  const p = el("p", { className: "project-finished" });
  p.dataset.keep = keyOf(m);
  p.append(issueLink(m, home), " ", issueTitle(m), " ",
    el("span", { className: "project-how", textContent: dotted(m.status.text, m.costMicroUSD > 0 && usd(m.costMicroUSD)) }));
  return p;
}

// finishedPart is what a step finished, on one line: the issue, or how many there are, which opens. One that was
// dropped is closed, not done.
function finishedPart(members: ProjectMember[], home: string): HTMLElement[] {
  const lines = members.map((m) => finishedLine(m, home));
  if (lines.length < 2) return lines;
  const fold = el("details", { className: "project-fold" });
  const cost = members.reduce((sum, m) => sum + m.costMicroUSD, 0);
  const how = members.some((m) => m.reason === "dropped") ? "closed" : "done";
  fold.append(el("summary", { textContent: dotted(`${lines.length} issues ${how}`, cost > 0 && usd(cost)) }), ...lines);
  return [fold];
}

// markOf is what stands on the steps' line, for the eye alone: the words beside it say the same.
export function markOf(sign: Node | string): HTMLElement {
  const mark = el("span", { className: "project-mark" });
  mark.setAttribute("aria-hidden", "true");
  mark.append(sign);
  return mark;
}

// withRuns is a release's title, or what it asks, each version in it a link to what GitHub ran for that tag. No tag
// holds a space.
function withRuns(words: string, r: ProjectRelease, home: string): (Node | string)[] {
  if (r.state === "waiting" || r.state === "unseen") return [words]; // no version has it yet
  const name = `${repoIn(home, r.repository)} `;
  if (!words.startsWith(name)) return [words];
  return [name, ...words.slice(name.length).split(/(, | and |: .*)/s).filter(Boolean).map((part) =>
    part.includes(" ") ? part : outLink(part, `https://github.com/${r.repository}/actions?query=${encodeURIComponent(`branch:${part}`)}`))];
}

// releaseItem is a release on the steps' line, in one sentence.
export function releaseItem(r: ProjectRelease, step: number, home: string): HTMLLIElement {
  const li = el("li", { className: "project-step project-release" });
  li.dataset.keep = `release ${r.repository} ${step}`;
  li.dataset.state = r.state;
  li.dataset.asks = String(!!r.need);
  const title = el("strong", { className: "project-title" });
  title.append(...withRuns(r.title, r, home));
  const words = el("p");
  words.append(title, " ", el("span", { className: "project-how", textContent: r.text }));
  li.append(markOf(icon(r.state === "done" ? "check" : r.state === "failed" ? "x" : "tag")), words);
  return li;
}

function stepItem(s: ProjectStep, home: string): HTMLLIElement {
  const li = el("li", { className: "project-step" });
  li.dataset.keep = `step ${s.number}`;
  li.dataset.state = s.state;
  if (s.state === "now") li.setAttribute("aria-current", "step");
  // The mark is the heading for the eye; a finished step shows it alone, beside its one line.
  const mark = markOf(s.state === "done" ? icon("check") : String(s.number));
  const name = el("h2", { className: s.state === "done" ? "sr-only" : "project-step-name",
    textContent: dotted(`Step ${s.number}`, s.state !== "later" && s.state) });
  li.append(mark, name);
  const over = (m: ProjectMember) => m.reason === "done" || m.reason === "dropped";
  const left = s.members.filter((m) => !over(m));
  if (left.length > 0) {
    const cards = el("ul", { className: "project-cards" });
    cards.append(...left.map((m) => memberCard(m, home)));
    li.append(cards);
  }
  li.append(...finishedPart(s.members.filter(over), home));
  if (s.restricted) li.append(el("p", { className: "project-unread", textContent: `${plural(s.restricted, "issue", "issues")} you can't see` }));
  return li;
}

const waitWords = (n = 0): string => (n > 0 ? plural(n, "issue waits for it", "issues wait for it") : "");

// releaseNeed asks for a release, which is made outside Maku: there is nothing to press here.
function releaseNeed(r: ProjectRelease, need: string, step: number, home: string): HTMLLIElement {
  const li = el("li", { className: "project-need" });
  li.dataset.keep = `need release ${r.repository} ${step}`;
  const ask = el("p", { className: "project-need-ask" });
  ask.append(...withRuns(need, r, home));
  li.append(icon("clock"), ask, el("p", { className: "project-need-why", textContent: waitWords(r.waitedBy) }));
  return li;
}

// needItem is one thing the project waits on the viewer for: the act, the issue, and what it holds back.
function needItem(m: ProjectMember, need: ProjectNeed, home: string): HTMLLIElement {
  const li = el("li", { className: "project-need" });
  li.dataset.keep = `need ${keyOf(m)}`;
  const act = el("a", { className: "primary", href: cardLink(need.room, need), textContent: need.label });
  act.setAttribute("aria-label", `${need.label}: ${m.title}`);
  li.append(icon("clock"), el("p", { className: "project-need-ask", textContent: need.text }),
    el("p", { className: "project-need-why", textContent: dotted(`${nameOf(m, home)} ${m.title}`, waitWords(m.waitedBy)) }), act);
  return li;
}

// projectBody is the page under its header: the totals and the project's own control, what needs the viewer, the
// steps in order, what is not started, and the counts of what is not listed.
function projectBody(v: ProjectView, presses: ProjectPresses, now: number): Node[] {
  const summary = el("p", { className: "project-summary" });
  summary.append(el("span", { className: "project-progress", textContent: `${progressWords(v.progress)} done` }));
  if (v.needsYou > 0) summary.append(el("span", { className: "needs-pill", textContent: plural(v.needsYou, "needs you", "need you") }));
  const amount = amountPart(v);
  if (amount) summary.append(amount);
  else if (v.costMicroUSD !== undefined) {
    const cost = el("span", { className: "project-cost" });
    cost.append(el("span", { className: "fact-label", textContent: "Cost" }), ` ${usd(v.costMicroUSD)}`);
    summary.append(cost);
  }
  if (v.state === "closed") summary.append(el("span", { className: "chip", textContent: "Closed" }));
  const umbrella = el("span", { className: "project-umbrella" });
  umbrella.append(outLink(`${v.repository}#${v.issue}`, v.url));
  summary.append(umbrella);
  const end = control(v, presses.press, now);
  if (end) summary.append(end);
  const out: Node[] = [summary, presses.said[0], ...note(v)];
  const needs = [
    ...amountNeed(v, presses.press),
    ...v.steps.flatMap((s) => [
      ...(s.releases ?? []).flatMap((r) => (r.need ? [releaseNeed(r, r.need, s.number, v.repository)] : [])),
      ...s.members.flatMap((m) => (m.need ? [needItem(m, m.need, v.repository)] : [])),
    ]),
  ];
  if (needs.length > 0) {
    const list = el("ul", { className: "project-needs" });
    list.setAttribute("aria-label", "Needs you");
    list.append(...needs);
    out.push(list);
  }
  if (v.steps.length === 0 && !v.notStarted?.length) {
    out.push(el("p", { className: "project-empty", textContent: "No members you can see yet. Add sub-issues to the umbrella issue on GitHub." }));
  } else {
    const steps = el("ol", { className: "rooms project-steps" });
    steps.append(...v.steps.flatMap((s) => [...(s.releases ?? []).map((r) => releaseItem(r, s.number, v.repository)), stepItem(s, v.repository)]));
    out.push(steps);
  }
  out.push(unstarted(v, presses, (m, quiet) => memberCard(m, v.repository, quiet)));
  const foot = footerWords(v);
  if (foot) out.push(el("p", { className: "project-footer", textContent: foot }));
  return out;
}

// mountProject renders /projects/{id}: the shell with a breadcrumb back to the index, the totals,
// what needs the viewer and the members by step. The project is read before the shell is mounted, so the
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
  const h1 = shell.header.querySelector("h1");
  const crumb = shell.header.querySelector('.breadcrumb [aria-current="page"]');
  // The current crumb mirrors <h1>, so mobile CSS can collapse the duplicate without dropping aria-current.
  crumb?.classList.add("crumb-current", "crumb-dup");
  shell.main.append(loadingSkeleton("Loading the project…"));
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
  // paint leaves the DOM, and so the focus, alone when a refresh changes nothing, and while a press is on its way
  // or a question is open (pressed is the redraw that follows one).
  let shown = "", view = first.view;
  const presses = projectPresses({ id, body, get, view: () => view, redraw: async () => {
    const next = await latest();
    if (next && "view" in next) paint(next.view, undefined, true);
  } });
  const paint = (v: ProjectView, followEpoch?: number, pressed = false) => {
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
    if (key === shown || (!pressed && presses.holds())) return;
    shown = key;
    view = v;
    presses.clear();
    const said = presses.said.find((p) => p === document.activeElement);
    keepPlace(body, () => body.replaceChildren(...projectBody(v, presses, at)));
    said?.focus({ preventScroll: true }); // the same line, put back: the keyboard goes on from there
  };
  // latest is undefined when a read asked for since has answered first: a slow answer never covers a newer one.
  let asked = 0, answered = 0;
  const latest = async (): Promise<Read | undefined> => {
    const mark = ++asked;
    const next = await read();
    if (mark < answered) return undefined;
    answered = mark;
    return next;
  };
  paint(first.view);
  mountAutoRefresh(tools, async () => {
    const followEpoch = follow.epoch();
    const next = await latest();
    if (!next) return true;
    if ("view" in next) {
      notice.textContent = "";
      paint(next.view, followEpoch);
      return true;
    }
    notice.textContent = "missing" in next ? "This project is gone, or you can no longer read it." : next.error;
    return false;
  }, refresh);
}
