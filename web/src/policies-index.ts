// SPDX-License-Identifier: Apache-2.0

// The Policies index, /policies: one row per repository the reader may read, the one whose policy is
// closest to going live first. A row opens to its policies: what was agreed, the wrong calls, the
// drill and the next step. Rows fill in one by one, so a slow repository holds nothing up.

import { modeBadge, statePill } from "./badges";
import { evidenceBar } from "./class-card";
import { decisionCounts, type DecisionCounts } from "./decisions";
import { grouped, plural } from "./format";
import { limiter } from "./limiter";
import { policiesTable, type PolicyReport } from "./policy-page";
import { closest, closestFirst, compareRepositories, nextStep, nothingCounted, refusedBinding, stepNode } from "./policy-progress";
import { readQuery, syncQuery } from "./query";
import { fetchInstall } from "./install-banner";
import { bindingHealth, evidenceErrorText, failed, pending, poll, readRecent, settingsFrame, type ClassReport, type Report } from "./settings";
import { explain, read } from "./settings-api";
import { loadingSkeleton, renderFetchError } from "./states";
import { canonicalRepository } from "./repository";
import { repoPath } from "./summary";
import type { ThemeController } from "./theme";

type Status = "all" | "eligible" | "shadow" | "live";
const STATUSES: [Status, string][] = [["all", "All"], ["eligible", "Eligible"], ["shadow", "Shadow"], ["live", "Live"]];
const COLUMNS = ["Repository", "Policies", "Merged on its own, 30 days", "Merged after approval, 30 days", "Next step"];
const AT_ONCE = 4; // reads of one kind in flight

interface Row {
  repository: string;
  body: HTMLTableSectionElement;
  report?: Report;
  failed?: boolean;
  counts?: DecisionCounts | null; // null: read, and there is none to show
  opened?: boolean; // what the reader chose; until then the status filter decides
}

function el<K extends keyof HTMLElementTagNameMap>(tag: K, text?: string, cls?: string): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (text !== undefined) e.textContent = text;
  if (cls) e.className = cls;
  return e;
}

function link(href: string, text: string): HTMLAnchorElement {
  const a = el("a", text);
  a.href = href;
  return a;
}

const policyHref = (repository: string, name: string) => `/policies/${repoPath(repository)}#class-${encodeURIComponent(name)}`;

function reading(title: string): HTMLElement {
  const s = el("span", "\u2026", "reading");
  s.title = title;
  return s;
}

function headed(cls: string, heads: string[]): HTMLTableElement {
  const t = el("table", undefined, `rooms settings-table ${cls}`);
  const tr = el("tr");
  for (const h of heads) {
    const th = el("th", h);
    th.scope = "col";
    tr.append(th);
  }
  t.append(el("thead"));
  t.tHead!.append(tr);
  return t;
}

function cells(row: HTMLTableRowElement, heads: string[], values: (string | Node)[]): HTMLTableRowElement {
  row.append(...values.map((v, i) => {
    const td = el("td");
    td.dataset.label = heads[i]; // a stacked phone table shows it
    td.append(v);
    return td;
  }));
  return row;
}

function modeWords(r: Report): string {
  const n = (mode: string) => r.classes.filter((c) => c.mode === mode).length;
  return `${n("live")} live, ${n("shadow")} shadow`;
}

function nextCell(r: Report): string | Node {
  const c = closest(r);
  if (!c) return pending(r) ? "Reading evidence\u2026" : r.classes.length ? "Nothing waits to go live" : "No policy here";
  const box = el("span", undefined, "next-step");
  box.append(link(policyHref(r.repository, c.class), c.class), " ", stepNode(nextStep(r, c)));
  return box;
}

const drillWords = (d: string) => d === "passed" ? "Done" : !d || d === "none" ? "Not done" : d.replaceAll("_", " ");
const POLICY_COLUMNS = ["Policy", "Mode", "Agreed", "Wrong calls", "Rollback drill", "Next step"];

function policyRow(r: Report, c: ClassReport): HTMLTableRowElement {
  const e = c.evidence;
  const agreed = !e && refusedBinding(r, c.class) ? "-" : !e ? reading("The factory is reading this policy's pull requests from GitHub; the row fills in on its own.")
    : c.mode === "shadow" ? evidenceBar(e, e.eligible, true)
      : c.mode === "live" ? `${grouped(e.outcomes?.merges ?? 0)} merged` : "-";
  return cells(el("tr"), POLICY_COLUMNS, [link(policyHref(r.repository, c.class), c.class), modeBadge(c.mode), agreed,
    e ? grouped(e.bad) : "-", e ? drillWords(e.drill) : "-", stepNode(nextStep(r, c))]);
}

// policiesOf is a row's inside: the policies show lets through, those with nothing counted folded.
function policiesOf(r: Report, show: (c: ClassReport) => boolean, foldOpen: boolean): HTMLElement[] {
  const out: HTMLElement[] = [];
  const health = bindingHealth(r);
  if (health) out.push(el("p", health, "repository-health"));
  if (r.evidenceError) out.push(el("p", `The last evidence read failed: ${evidenceErrorText(r.evidenceError)}.`, "evidence-error"));
  const all = closestFirst(r).filter(show);
  const empty = all.filter((c) => nothingCounted(c) && !refusedBinding(r, c.class));
  const counted = all.filter((c) => !empty.includes(c));
  if (counted.length) {
    const t = headed("evidence-table", POLICY_COLUMNS);
    const body = el("tbody");
    body.append(...counted.map((c) => policyRow(r, c)));
    t.append(body);
    out.push(t);
  }
  if (empty.length) {
    const fold = el("details", undefined, "no-evidence");
    fold.open = foldOpen;
    const ul = el("ul");
    for (const c of empty) {
      const li = el("li");
      li.append(link(policyHref(r.repository, c.class), c.class), " ", modeBadge(c.mode));
      ul.append(li);
    }
    fold.append(el("summary", `No evidence yet (${empty.length})`), ul);
    out.push(fold);
  }
  if (!all.length) out.push(el("p", r.classes.length ? "No policy here matches the filter." : "No policy here."));
  return out;
}

let ids = 0;

export async function mountIndex(app: HTMLElement, get: typeof fetch, theme?: ThemeController): Promise<void> {
  const main = settingsFrame(app, "Repositories", "/policies", theme, get);
  main.replaceChildren(loadingSkeleton("Loading repositories"));
  const caps = (await fetchInstall(get))?.capabilities;
  if (caps?.policies === false) {
    if (!caps.skills && !caps.recommendations) {
      main.replaceChildren(el("p", "This install serves no policies, skills or suggestions.", "notice"));
      return;
    }
    try {
      const { repositories } = await read<{ repositories: string[] }>("/api/handoffs/repositories", get);
      if (!repositories.length) {
        main.replaceChildren(el("p", "No repository you can read is served by the factory."));
        return;
      }
      const list = el("ul", undefined, "repo-skills-index");
      for (const repository of repositories) {
        const li = el("li");
        li.append(link(`/policies/${repoPath(canonicalRepository(repository))}${caps.skills ? "?tab=skills" : "?tab=suggestions"}`, repository));
        list.append(li);
      }
      main.replaceChildren(list);
    } catch (e) { failed(main, e, () => void mountIndex(app, get, theme)); }
    return;
  }
  let repositories: string[];
  let policies: PolicyReport[] | undefined;
  try {
    [repositories, policies] = await Promise.all([
      read<{ repositories: string[] }>("/api/policy/repositories", get).then((x) => x.repositories),
      read<{ policies: PolicyReport[] }>("/api/policy/policies", get).then((x) => x.policies, () => undefined),
    ]);
  } catch (e) { failed(main, e, () => void mountIndex(app, get, theme)); return; }

  const catalog = policies?.length ? [el("h2", "Policy catalog"), policiesTable(policies)] : [];
  if (!repositories.length) {
    main.replaceChildren(el("p", "No repository you can read is configured."), ...catalog);
    return;
  }

  const table = headed("repo-table", COLUMNS);
  const rows: Row[] = repositories.map((repository) => ({ repository, body: el("tbody") }));
  const filter = filterBar(() => drawAll());
  const note = el("p", "", "evidence-age");
  note.setAttribute("role", "status");
  main.replaceChildren(filter.box, note, table, ...catalog);

  const matches = (row: Row, c: ClassReport): boolean => {
    const s = filter.status;
    return filter.words.every((w) => `${row.repository} ${row.report?.repositoryObject ?? ""} ${c.class}`.toLowerCase().includes(w))
      && (s === "all" || (s === "eligible" ? c.mode === "shadow" && c.evidence?.eligible === true && !refusedBinding(row.report!, c.class) : c.mode === s));
  };
  const matchesName = (row: Row) => filter.words.every((w) => `${row.repository} ${row.report?.repositoryObject ?? ""}`.toLowerCase().includes(w));
  // A row still being read stays while its name fits: what is inside is not known yet.
  const shown = (row: Row): boolean => row.report
    ? row.report.classes.some((c) => matches(row, c)) || (filter.status === "all" && matchesName(row))
    : matchesName(row) && (!row.failed || filter.status === "all");
  // A row opens on its own when the filter found something inside it.
  const isOpen = (row: Row) => row.opened ?? (filter.status !== "all" || (filter.words.length > 0 && !matchesName(row)));

  const draw = (row: Row) => {
    const r = row.report;
    if (!r) return;
    const had = document.activeElement instanceof HTMLElement && row.body.contains(document.activeElement) ? document.activeElement.dataset.act ?? "link" : undefined;
    const foldOpen = row.body.querySelector<HTMLDetailsElement>("details.no-evidence")?.open === true;
    const name = el("div", undefined, "repo-name");
    const toggle = el("button", undefined, "row-toggle");
    toggle.type = "button";
    toggle.dataset.act = "toggle";
    toggle.setAttribute("aria-label", `Policies of ${row.repository}`);
    toggle.setAttribute("aria-expanded", String(isOpen(row)));
    const a = link(`/policies/${repoPath(row.repository)}`, row.repository);
    name.append(toggle, a);
    const refused = (r.bindings ?? []).filter((b) => !b.accepted).length;
    if (refused) name.append(statePill(plural(refused, "refused binding"), "warn"));
    const count = (n: number | undefined): string | Node => row.counts === undefined ? reading("The factory is reading this repository's decisions from GitHub.") : n === undefined ? "-" : grouped(n);
    const head = cells(el("tr", undefined, "repo-row"), COLUMNS, [name, modeWords(r), count(row.counts?.automatic), count(row.counts?.afterApproval), nextCell(r)]);
    const inside = el("tr", undefined, "repo-policies");
    const td = el("td");
    td.colSpan = COLUMNS.length;
    td.id = `repo-policies-${++ids}`;
    toggle.setAttribute("aria-controls", td.id);
    const fill = (foldWasOpen: boolean) => {
      inside.hidden = !isOpen(row);
      td.replaceChildren(...(inside.hidden ? [] : policiesOf(r, (c) => matches(row, c) || (filter.status === "all" && matchesName(row)), foldWasOpen)));
    };
    toggle.onclick = () => {
      row.opened = !isOpen(row);
      toggle.setAttribute("aria-expanded", String(row.opened));
      fill(false);
    };
    inside.append(td);
    fill(foldOpen);
    row.body.replaceChildren(head, inside);
    if (had) (had === "toggle" ? toggle : a).focus();
  };
  const drawAll = () => {
    for (const row of rows) {
      draw(row);
      row.body.hidden = !shown(row);
    }
    filter.say(rows.filter((r) => !r.body.hidden).length, rows.length);
  };

  const waiting = (row: Row) => row.body.replaceChildren(cells(el("tr", undefined, "repo-row"), COLUMNS,
    [link(`/policies/${repoPath(row.repository)}`, row.repository), ...Array.from({ length: 4 }, () => reading("Reading this repository's policies."))]));
  // place moves one row where it belongs: read ones closest first, then those still being read, and
  // those that could not be read last. A row the reader is in stays where it is.
  const group = (row: Row) => row.report ? 0 : row.failed ? 2 : 1;
  const order = (a: Row, b: Row) => group(a) - group(b) || (a.report && b.report ? compareRepositories(a.report, b.report) : rows.indexOf(a) - rows.indexOf(b));
  const place = (row: Row) => {
    if (row.opened || row.body.contains(document.activeElement)) return;
    const after = [...table.tBodies].map((b) => rows.find((x) => x.body === b)!).find((x) => x !== row && order(row, x) < 0);
    table.insertBefore(row.body, after?.body ?? null);
  };
  for (const row of rows) {
    waiting(row);
    table.append(row.body);
  }

  const reports = limiter(AT_ONCE);
  const decisions = limiter(AT_ONCE);
  const settle = (row: Row) => { draw(row); place(row); drawAll(); };
  const readReport = async (row: Row): Promise<boolean> => {
    try {
      row.report = (await reports(() => read<{ report: Report }>(`/api/policy/repositories/${row.repository}?summary=1`, get))).report;
      row.failed = false;
    } catch (e) {
      if (row.report) return true; // what it read before still stands
      row.failed = true;
      const tr = cells(el("tr", undefined, "repo-row"), COLUMNS, [link(`/policies/${repoPath(row.repository)}`, row.repository), ""]);
      const why = tr.cells[1];
      why.colSpan = COLUMNS.length - 1;
      delete why.dataset.label; // no column's label describes it
      why.append(renderFetchError(`Not readable: ${explain(e instanceof Error ? e.message : String(e))}`, () => {
        row.failed = false;
        waiting(row);
        void fill(row);
      }));
      row.body.replaceChildren(tr);
    }
    settle(row);
    return !row.failed;
  };
  const fill = async (row: Row) => {
    if (!(await readReport(row)) || row.counts !== undefined) return;
    const recent = await decisions(() => readRecent(row.repository, get));
    row.counts = recent ? decisionCounts(recent) : null;
    settle(row);
  };
  drawAll();
  await Promise.all(rows.map(fill));

  // A pod with no evidence cached answers without it and starts reading: ask again until it lands (#629).
  const cold = () => rows.filter((r) => r.report && pending(r.report));
  const sayCold = (gaveUp: boolean) => {
    const n = cold().length;
    note.textContent = !n ? "" : gaveUp ? "Evidence is still updating. Reload to check again." : `Reading evidence for ${plural(n, "repository", "repositories")}\u2026`;
    note.hidden = !n;
  };
  sayCold(false);
  void (async () => {
    for (let n = 0; n < poll.times && cold().length; n++) {
      await new Promise((go) => setTimeout(go, poll.every));
      if (!app.contains(table)) return; // the page moved on
      await Promise.all(cold().map(readReport));
      sayCold(false);
    }
    if (poll.times > 0 && app.contains(table)) sayCold(true);
  })();
}

interface Filter { box: HTMLElement; status: Status; words: string[]; say(shown: number, of: number): void }

// filterBar is the search and the status choice over the rows, both kept in the address.
function filterBar(changed: () => void): Filter {
  const box = el("div", undefined, "filter evidence-filter");
  const search = el("input");
  search.type = "search";
  search.id = `filter-policies-${++ids}`;
  search.name = "q";
  search.value = readQuery("q");
  search.placeholder = "Repository or policy\u2026";
  search.spellcheck = false;
  search.autocomplete = "off";
  const label = el("label", "Filter repositories");
  label.htmlFor = search.id;
  const group = el("div", undefined, "evidence-status-filter");
  group.setAttribute("role", "group");
  group.setAttribute("aria-label", "Policies to show");
  const count = el("span", "", "filter-count");
  count.setAttribute("aria-live", "polite");
  const empty = el("p", undefined, "filter-empty");
  empty.hidden = true;
  const split = () => search.value.toLowerCase().split(/\s+/).filter(Boolean);
  const asked = readQuery("status") as Status;
  const f: Filter = {
    box, status: STATUSES.some(([s]) => s === asked) ? asked : "all", words: split(),
    say(shown, of) {
      count.textContent = `${shown} of ${plural(of, "repository", "repositories")}`;
      empty.hidden = shown > 0;
      if (shown > 0) { empty.replaceChildren(); return; }
      const clear = el("button", "Clear");
      clear.type = "button";
      clear.onclick = () => { search.value = ""; f.status = "all"; apply(); search.focus(); };
      empty.replaceChildren("No repository matches the filter. ", clear);
    },
  };
  const buttons = STATUSES.map(([value, text]) => {
    const b = el("button", text);
    b.type = "button";
    b.dataset.status = value;
    b.onclick = () => { f.status = value; apply(); };
    return b;
  });
  const press = () => { for (const b of buttons) b.setAttribute("aria-pressed", String(b.dataset.status === f.status)); };
  const apply = () => {
    f.words = split();
    press();
    syncQuery({ q: search.value.trim(), status: f.status === "all" ? "" : f.status });
    changed();
  };
  press();
  group.append(...buttons);
  search.addEventListener("input", apply);
  search.addEventListener("keydown", (e) => {
    if (e.key === "Escape" && search.value) { search.value = ""; apply(); }
  });
  const slash = (e: KeyboardEvent) => {
    if (!search.isConnected) { document.removeEventListener("keydown", slash); return; }
    const t = e.target;
    if (e.key !== "/" || e.ctrlKey || e.metaKey || e.altKey) return;
    if (t instanceof HTMLElement && (["INPUT", "TEXTAREA", "SELECT"].includes(t.tagName) || t.isContentEditable)) return;
    e.preventDefault();
    search.focus();
  };
  document.addEventListener("keydown", slash);
  box.append(label, search, group, count, empty);
  return f;
}
