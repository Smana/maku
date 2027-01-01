// SPDX-License-Identifier: Apache-2.0

// One repository's page, /policies/<owner>/<name>, in tabs with an address each: its policies, what
// they decided lately, the bindings to edit, its skills, and what Maku suggests. A tab is switched in
// place, so an edit not checked yet survives a look at another one. Policies, skills and suggestions have
// their own switches and their own reads: an install with one of them off, or a failed read, still shows
// the others.

import { modeBadge } from "./badges";
import { SignInRequired } from "./api";
import { bindingEditor } from "./binding-editor";
import { classCard, defaultWorkflowLine, workflowLines } from "./class-card";
import { commandText } from "./commands";
import { recentDecisions } from "./decisions";
import { filterField } from "./filter";
import { fetchInstall } from "./install-banner";
import { INTROS } from "./intros";
import { outLink } from "./links";
import { describeGuardrails, modeMeaning } from "./policy-describe";
import { closestFirst, livePolicies } from "./policy-progress";
import { sentenceNode } from "./sentence";
import type { PolicyReport } from "./policy-page";
import { bindingHealth, evidenceAge, failed, pending, poll, readRecent, settingsFrame, type ClassReport, type Readiness, type Report, type RepositoryPage } from "./settings";
import { conditionWords, fileLine, LADDER_LEGEND, moveLine, policyFile, policyState, read, servingStatus, timeText } from "./settings-api";
import { loadingSkeleton, renderFetchError } from "./states";
import { renderSkillsTab } from "./skills";
import { renderSuggestions } from "./suggestions";
import { repoPath } from "./summary";
import type { ThemeController } from "./theme";
import { pickedWorkflow } from "./workflow-words";

type Tab = "policies" | "decisions" | "edit" | "skills" | "suggestions";
const TABS: [Tab, string][] = [["policies", "Policies"], ["decisions", "Decisions"], ["edit", "Edit"], ["skills", "Skills"], ["suggestions", "Suggestions"]];

function el<K extends keyof HTMLElementTagNameMap>(tag: K, text?: string, cls?: string): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (text !== undefined) e.textContent = text;
  if (cls) e.className = cls;
  return e;
}

// repositoryHref is a tab's address; Policies is the page's own.
export const repositoryHref = (repository: string, tab: Tab = "policies") => `/policies/${repoPath(repository)}${tab === "policies" ? "" : `?tab=${tab}`}`;

// tabOf is the tab an address opens. A link to a policy or to a binding opens the tab that holds it,
// whatever else the address says: such links are older than the tabs.
export function tabOf(search: string, hash: string): Tab {
  if (hash.startsWith("#class-")) return "policies";
  if (hash.startsWith("#binding-")) return "edit";
  const asked = new URLSearchParams(search).get("tab");
  return TABS.find(([tab]) => tab === asked)?.[0] ?? "policies";
}

// hardeningLine is the repository's readiness as one sentence (H5). A reader is told ready, not ready
// or unread only, and who can see more: which facts are missing is the admins' to read.
export function hardeningLine(h: Readiness): string {
  if (h.missing?.includes("error")) return "Hardening readiness could not be read just now.";
  if (h.hardened) return "Hardened: every readiness fact holds.";
  return "Not hardened. An admin of this install can see which readiness facts are missing.";
}

export async function repositoryPage(app: HTMLElement, repository: string, get: typeof fetch, theme?: ThemeController): Promise<void> {
  const main = settingsFrame(app, repository, "/policies", theme, get,
    { crumbs: [{ label: "Repositories", href: "/policies" }, { label: repository }], intro: INTROS.repository });
  main.replaceChildren(loadingSkeleton(`Loading ${repository}`));
  const caps = (await fetchInstall(get))?.capabilities;
  const tabs = TABS.filter(([tab]) => tab === "skills" ? caps?.skills : tab === "suggestions" ? caps?.skills || caps?.recommendations : caps?.policies !== false);
  if (tabs.length === 0) {
    main.replaceChildren(el("p", "This install serves no policies, skills or suggestions.", "notice"));
    return;
  }

  const panels = new Map<Tab, HTMLElement>();
  const links = new Map<Tab, HTMLAnchorElement>();
  const nav = el("nav", undefined, "page-tabs");
  nav.setAttribute("aria-label", repository);
  for (const [tab, label] of tabs) {
    const a = el("a", label);
    a.href = repositoryHref(repository, tab);
    links.set(tab, a);
    nav.append(a);
    const panel = el("section", undefined, `repository-${tab}`);
    panel.setAttribute("aria-label", label);
    panels.set(tab, panel);
  }
  const loaded = panels.has("policies") ? await policyTabs(app, main, panels, repository, get, theme) : undefined;
  if (loaded === null) return;
  main.replaceChildren(nav, ...panels.values());
  const openSkills = panels.has("skills") ? skillsPanel(panels.get("skills")!, repository, get) : undefined;
  const suggestions = panels.get("suggestions");

  // route shows what the address asks for; focus takes the reader to what a link names.
  const route = (focus: boolean) => {
    const { search, hash } = location;
    const asked = tabOf(search, hash);
    const tab = panels.has(asked) ? asked : tabs[0][0];
    for (const [t, panel] of panels) {
      panel.hidden = t !== tab;
      if (t === tab) links.get(t)!.setAttribute("aria-current", "page");
      else links.get(t)!.removeAttribute("aria-current");
    }
    if (tab === "decisions") loaded?.openDecisions();
    if (tab === "policies") loaded?.policies.shown();
    if (tab === "skills") openSkills?.(new URLSearchParams(search).get("skill") ?? "");
    if (tab === "suggestions" && !suggestions!.childElementCount) renderSuggestions(suggestions!, repository, caps ?? {}, get);
    if (hash.startsWith("#class-")) loaded?.policies.open(named(hash));
    else if (hash.startsWith("#binding-")) reveal(document.getElementById(named(hash)));
    else if (focus) links.get(tab)!.focus();
  };
  // A link inside the page changes its address, not the page.
  main.addEventListener("click", (e) => {
    const a = e.target instanceof Element ? e.target.closest("a") : null;
    if (!a || e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || a.target) return;
    const u = new URL(a.href, location.href);
    if (u.origin !== location.origin || u.pathname !== new URL(repositoryHref(repository), location.href).pathname) return;
    e.preventDefault();
    if (u.href !== location.href) history.pushState(null, "", u);
    route(true);
  });
  const back = () => {
    if (main.isConnected) route(false);
    else window.removeEventListener("popstate", back);
  };
  window.addEventListener("popstate", back);
  route(false);
}

// policyTabs reads the repository's policies and fills their three tabs. A failed read is said in each
// of them; with no other tab to show, it is the page's own failure, and the answer is null.
async function policyTabs(app: HTMLElement, main: HTMLElement, panels: Map<Tab, HTMLElement>, repository: string, get: typeof fetch, theme?: ThemeController) {
  try {
    const [body, policySpecs] = await Promise.all([
      read<RepositoryPage>(`/api/policy/repositories/${repository}`, get),
      read<{ policies: PolicyReport[] }>("/api/policy/policies", get)
        .then((x) => Object.fromEntries(x.policies.map((p) => [p.name, p.spec])), () => ({})),
    ]);
    const page: RepositoryPage = { ...body, policySpecs };
    const policies = policiesPanel(app, panels.get("policies")!, page, repository, get);
    panels.get("edit")!.append(...editPanel(page, get));
    return { policies, openDecisions: decisionsPanel(panels.get("decisions")!, page, repository, get) };
  } catch (e) {
    const retry = () => void repositoryPage(app, repository, get, theme);
    if (!panels.has("skills") && !panels.has("suggestions")) { failed(main, e, retry); return null; }
    for (const tab of ["policies", "decisions", "edit"] as const) failed(panels.get(tab)!, e, retry);
    return undefined;
  }
}

// skillsPanel draws the repository's skills, or the one the address names, when its tab opens.
function skillsPanel(panel: HTMLElement, repository: string, get: typeof fetch): (skill: string) => void {
  const notice = el("p", undefined, "tab-notice");
  notice.setAttribute("role", "status");
  const content = el("div");
  panel.append(notice, content);
  let shown: string | undefined;
  return (skill) => {
    if (skill === shown) return;
    shown = skill;
    notice.textContent = "";
    content.replaceChildren(loadingSkeleton("Loading skills"));
    void renderSkillsTab(content, repository, get, (msg, tone = "") => {
      notice.textContent = msg;
      if (tone) notice.dataset.tone = tone;
      else delete notice.dataset.tone;
    }, skill || undefined, () => shown === skill);
  };
}

// named is the id a fragment names; one that is not valid encoding is taken as written.
function named(hash: string): string {
  try { return decodeURIComponent(hash.slice(1)); } catch { return hash.slice(1); }
}

// reveal brings e into view and gives it the keyboard.
function reveal(e: HTMLElement | null) {
  if (!e) return;
  const target = e.querySelector<HTMLElement>("summary, input, a, button") ?? e;
  if (target.parentElement instanceof HTMLDetailsElement) target.parentElement.open = true;
  e.scrollIntoView?.({ block: "start" });
  target.focus({ preventScroll: true });
}

function policiesPanel(app: HTMLElement, panel: HTMLElement, page: RepositoryPage, repository: string, get: typeof fetch) {
  const r = page.report;
  panel.append(repositoryHeader(r));
  if (r.hardening) {
    const h = el("p", hardeningLine(r.hardening), "hardening-readiness");
    h.dataset.hardened = String(r.hardening.hardened);
    panel.append(h);
  }
  const classes = el("section", undefined, "policy-classes");
  const age = el("p", undefined, "evidence-age");
  classes.append(age);
  // The closest to going live first, in the order of the first read: a later one moves no row.
  const first = closestFirst(r).map((c) => c.class);
  const rank = (c: ClassReport) => { const i = first.indexOf(c.class); return i < 0 ? first.length : i; };
  const order = (x: Report) => [...x.classes].sort((a, b) => rank(a) - rank(b));
  const cards = new Map<string, { key: string; card: HTMLElement }>();
  let behind = false; // a card in use was left as it is: what it shows is older than the last read
  const again = async () => ({ ...await read<RepositoryPage>(`/api/policy/repositories/${repository}`, get), policySpecs: page.policySpecs });
  // draw redraws only the cards whose policy changed. One with a question open waits, unless the answer
  // to that question is what redraws it (acted).
  const draw = (p: RepositoryPage, acted?: string) => {
    age.replaceChildren(...evidenceAge(p.report));
    behind = false;
    const kept = new Set<string>();
    for (const c of order(p.report)) {
      kept.add(c.class);
      const key = cardKey(c, p);
      const had = cards.get(c.class);
      if (had?.key === key) continue;
      if (had && c.class !== acted && had.card.querySelector(".confirm-box, [aria-busy]")) { behind = true; continue; }
      const card = classCard(c, { page: p, get, refresh });
      if (had) swap(had.card, card);
      else classes.append(card);
      cards.set(c.class, { key, card });
    }
    for (const [name, { card }] of cards) if (!kept.has(name)) { card.remove(); cards.delete(name); }
  };
  const refresh = async (cls: string) => {
    let unread: HTMLElement | undefined;
    try { draw(await again(), cls); filter.apply(); }
    catch (e) {
      if (e instanceof SignInRequired) throw e;
      unread = el("p", "This page could not be read again. Reload it to see the change.", "notice");
    }
    const outcome = cards.get(cls)?.card.querySelector<HTMLElement>(".class-outcome");
    if (unread) outcome?.append(unread);
    outcome?.focus();
  };
  draw(page);
  const filter = filterField({ label: "Filter policies", noun: ["policy", "policies"],
    items: () => [...classes.querySelectorAll<HTMLElement>("article.class-card")],
    text: (c) => ["h3", ".mode-badge"].map((q) => c.querySelector(q)?.textContent ?? "").join(" ") });
  const input = filter.box.querySelector<HTMLInputElement>('input[type="search"]');
  if (input) {
    input.name = "q";
    input.placeholder = "Filter by name or mode\u2026";
    input.spellcheck = false;
  }
  panel.append(filter.box, classes, ...sharedFolds(page));
  void (async () => {
    let cur = page;
    for (let n = 0; n < poll.times && (pending(cur.report) || behind); n++) {
      await new Promise((res) => setTimeout(res, poll.every));
      if (!app.contains(classes)) return;
      try { cur = await again(); }
      catch { continue; }
      draw(cur);
      filter.apply();
    }
  })();
  return {
    // shown puts the filter back in the address, which a look at another tab dropped.
    shown: () => filter.apply(),
    // open takes the reader to one policy's card, past a filter that hides it.
    open: (id: string) => {
      const card = [...classes.querySelectorAll<HTMLElement>("article.class-card")].find((c) => c.id === id);
      if (!card) return;
      if (card.hidden && input) {
        input.value = "";
        filter.apply();
      }
      for (const c of classes.querySelectorAll<HTMLElement>("[data-linked]")) delete c.dataset.linked;
      card.dataset.linked = "true";
      reveal(card);
    },
  };
}

// cardKey is everything a policy's card is drawn from, to tell whether a new read changes it.
function cardKey(c: ClassReport, p: RepositoryPage): string {
  const r = p.report, st = r.repositoryStatus?.status, mine = (x: { class: string }) => x.class === c.class;
  return JSON.stringify([c, r.bindings?.find((b) => b.name === c.class), st?.authority, st?.classes?.find((x) => x.name === c.class), st?.promotions?.filter(mine),
    p.promotions.filter(mine), p.exceptions.filter(mine), p.you]);
}

// swap puts next where was is, with the folds that were open, what the last act answered and the
// keyboard where they were.
function swap(was: HTMLElement, next: HTMLElement) {
  const name = (d: Element) => `${d.className} ${d.className === "class-fold" ? "" : d.querySelector("summary")?.textContent}`;
  const open = new Set([...was.querySelectorAll("details[open]")].map(name));
  for (const d of next.querySelectorAll("details")) if (open.has(name(d))) d.open = true;
  next.querySelector(".class-outcome")!.replaceChildren(...was.querySelector(".class-outcome")!.childNodes);
  if (was.dataset.linked) next.dataset.linked = was.dataset.linked;
  const at = document.activeElement instanceof HTMLElement && was.contains(document.activeElement) ? document.activeElement : undefined;
  was.replaceWith(next);
  if (!at) return;
  const same = [...next.querySelectorAll<HTMLElement>("summary, a, button")].find((x) => x.tagName === at.tagName && x.textContent === at.textContent);
  (same ?? next.querySelector<HTMLElement>("summary"))?.focus({ preventScroll: true });
}

// decisionsPanel reads the recent decisions, a GitHub search of seconds, the first time it is opened.
function decisionsPanel(panel: HTMLElement, page: RepositoryPage, repository: string, get: typeof fetch): () => void {
  const list = el("div", undefined, "recent-decisions");
  list.setAttribute("aria-live", "polite");
  const wait = () => list.replaceChildren(el("p", "Reading recent decisions\u2026", "reading"));
  const load = async () => {
    wait();
    const recent = await readRecent(repository, get);
    list.replaceChildren(!recent ? renderFetchError("The recent decisions could not be read. The policies on this page still work.", () => void load())
      : recent.decisions.length ? recentDecisions(recent, undefined, livePolicies(page.report))
        : el("p", "No decision was recorded in the last 30 days."));
  };
  const form = el("form", undefined, "timeline-form");
  form.noValidate = true;
  const pr = el("input");
  pr.type = "number";
  pr.name = "pr";
  pr.min = "1";
  pr.setAttribute("inputmode", "numeric");
  pr.autocomplete = "off";
  pr.placeholder = "PR #";
  pr.setAttribute("aria-label", "pull request number");
  const go = el("button", "Open its decisions");
  go.type = "submit";
  const err = el("p", undefined, "notice timeline-error");
  err.setAttribute("role", "alert");
  err.hidden = true;
  pr.oninput = () => {
    err.hidden = true;
    err.textContent = "";
    pr.removeAttribute("aria-invalid");
  };
  form.append(pr, go, err);
  form.onsubmit = (ev) => {
    ev.preventDefault();
    const raw = pr.value.trim();
    const num = Number(raw);
    if (!raw || !Number.isInteger(num) || num < 1) {
      err.textContent = "Enter a positive pull request number.";
      err.hidden = false;
      pr.setAttribute("aria-invalid", "true");
      pr.focus();
      return;
    }
    err.hidden = true;
    err.textContent = "";
    pr.removeAttribute("aria-invalid");
    location.assign(`/policies/${repoPath(repository)}/decisions/${num}`);
  };
  panel.append(list, el("h2", "Look up one pull request"), form);
  let opened = false;
  return () => {
    if (opened) return;
    opened = true;
    void load();
  };
}

// editPanel says first what saving does here, which is never a change to the repository.
function editPanel(page: RepositoryPage, get: typeof fetch): HTMLElement[] {
  const r = page.report;
  const file = policyFile(r);
  if (policyState(r) === "central") {
    return [sentenceNode("**Saving gives you YAML to commit.** Maku opens no pull request and changes nothing here: copy or download the Repository manifest, commit it with a pull request, and Flux applies it.", "edit-outcome"),
      bindingEditor(r, page.policySpecs ?? {}, page.you.maintainer, get)];
  }
  const say = sentenceNode(`**Nothing is saved here.** ${policyState(r) === "repository"
    ? `The policies are in \`${file}\`, which decides them. Change that file with a pull request.`
    : `This repository is not migrated yet, so its policies come from \`${file}\` or the factory's own configuration.`}`, "edit-outcome");
  if (policyState(r) === "repository") {
    const where = el("p");
    where.append(outLink(`Open ${file} on GitHub`, `https://github.com/${r.repository}/edit/${r.defaultBranch}/${file}`));
    return [say, where];
  }
  return [say];
}

// repositoryHeader says one line when all is well, and otherwise each problem in words.
function repositoryHeader(r: Report): HTMLElement {
  if (policyState(r) === "not-migrated") {
    const box = el("section", undefined, "not-migrated");
    box.append(commandText("Not migrated yet: `maku config migrate` prints its Repository.", "not-migrated-line"), ...fileLines(r));
    return box;
  }
  const st = servingStatus(r);
  const head = el("header", undefined, "policy-header");
  const health = bindingHealth(r);
  const words = conditionWords(st);
  const problems = words.filter((c) => (c.tone === "bad" || c.tone === "warn") && !(health && c.word === "Bindings refused"));
  // Not ready only repeats a problem that has its own words.
  const shown = problems.filter((c) => c.type !== "Ready" || (problems.length === 1 && !health));
  if (health) head.append(el("p", health, "repository-health"));
  if (shown.length) {
    const chips = el("ul", undefined, "policy-conditions");
    for (const c of shown) {
      const li = el("li", c.word, "policy-condition");
      li.dataset.tone = c.tone;
      chips.append(li);
    }
    head.append(chips);
  }
  for (const c of shown) {
    if (!c.message) continue;
    const parts = c.message.split(";").map((x) => x.trim()).filter(Boolean);
    if (c.word.startsWith("Not in sync:") && parts.length > 1) {
      const d = el("details", undefined, "policy-differences");
      const ul = el("ul");
      for (const x of parts) ul.append(el("li", x));
      d.append(el("summary", "What differs"), ul);
      head.append(d);
    } else head.append(el("p", `${c.word}: ${c.message}`, "policy-condition-message"));
  }
  if (!shown.length && !health) {
    const unread = words.filter((c) => c.tone === "unknown").map((c) => c.word);
    head.append(el("p", !words.length ? "The factory has not reported on this repository yet." : unread.length ? `No problem found. ${unread.join(". ")}.` : "Connected and valid", "policy-allwell"));
  }
  const drift = shown.some((c) => c.word.startsWith("Not in sync") && c.tone === "warn");
  head.append(...fileLines(r, drift), repositoryDetails(r));
  return head;
}

// fileLines say what the repository's policy file is to its policies; drift is said by a chip already.
function fileLines(r: Report, drift = false): HTMLElement[] {
  const out: HTMLElement[] = [];
  const file = fileLine(r);
  if (!(drift && !file.prominent)) {
    const p = el("p", file.text, "file-line");
    p.dataset.prominent = String(file.prominent);
    out.push(p);
  }
  const move = moveLine(r);
  if (move) out.push(commandText(move, "file-line"));
  return out;
}

// repositoryDetails folds what serves the repository, and its merge settings as resolved (Q8), each one
// the Factory's mergeDefaults filled marked so.
function repositoryDetails(r: Report): HTMLElement {
  const st = servingStatus(r);
  const d = el("details", undefined, "repository-merge");
  const dl = el("dl");
  const row = (k: string, v: string) => dl.append(el("dt", k), el("dd", v));
  row("Repository", r.repositoryObject!);
  if (st) row("Namespace", st.namespace);
  row("Policies decided by", policyState(r) === "repository" ? policyFile(r) : "the Repository object");
  const checks = st?.status.config?.checks;
  if (checks) {
    const hasFallback = checks === "invalid" && Boolean(st?.status.config?.lastValid?.some((e) => e.path === ".github/agent-checks.yaml"));
    row("Checks", hasFallback ? `${checks} (serving last valid revision)` : checks);
  }
  d.append(el("summary", "Repository and merge settings"), dl);
  const m = st?.status.merge;
  if (m) {
    const from = new Set(st?.status.mergeDefaulted ?? []);
    const ul = el("ul");
    for (const k of Object.keys(m).sort()) {
      const v = m[k];
      ul.append(el("li", `${k}: ${typeof v === "object" && v !== null ? JSON.stringify(v) : String(v)}${from.has(k) ? " (from the Factory)" : ""}`));
    }
    d.append(ul);
  }
  const at = el("p", "Policy read ", "policy-read");
  at.append(timeText(r.readAt), ".");
  d.append(at);
  return d;
}

// sharedFolds say once what holds for every policy here: what the modes mean, the workflows, the paths no
// policy may merge, the factory's guardrails and how sure a count makes anybody.
function sharedFolds(page: RepositoryPage): HTMLElement[] {
  const r = page.report;
  const fold = (cls: string, title: string, ...inside: HTMLElement[]) => {
    const d = el("details", undefined, cls);
    d.append(el("summary", title), ...inside);
    return d;
  };
  const list = (cls: string, items: (string | Node)[]) => {
    const ul = el("ul", undefined, cls);
    for (const x of items) {
      const li = el("li");
      li.append(x);
      ul.append(li);
    }
    return ul;
  };
  const code = (x: string) => el("code", x);
  const out = [fold("modes", "What the modes mean", list("mode-legend", ["live", "shadow", "off"].map((m) => {
    const s = el("span");
    s.append(modeBadge(m), ` ${modeMeaning(m).meaning}`);
    return s;
  })))];
  const workflows = workflowLines(page.catalogue), picked = pickedWorkflow(Object.values(page.catalogue?.profiles ?? {}));
  if (workflows.length) {
    const all = el("p"), a = el("a", "See each setting, and where it comes from");
    a.href = "/workflows";
    all.append(a);
    out.push(fold("repository-workflows", `Workflows (${workflows.length})`, ...defaultWorkflowLine(page.catalogue), list("workflow-list", workflows),
      ...(picked ? [el("p", picked)] : []), all));
  }
  const { protectedFiles, ...guardrails } = r.guardrails;
  const everywhere = Array.isArray(protectedFiles) ? protectedFiles as string[] : [];
  const added = (r.bindings ?? []).filter((b) => b.parameters.protectedFiles?.length);
  const paths = new Set([...everywhere, ...added.flatMap((b) => b.parameters.protectedFiles!)]);
  if (paths.size) {
    out.push(fold("protected-paths", `Protected paths (${paths.size})`,
      ...(everywhere.length ? [el("p", "No policy merges a pull request that touches one of these."), list("raw-pattern-list", everywhere.map(code))] : []),
      ...added.flatMap((b) => [el("p", `${b.name} also refuses these.`), list("raw-pattern-list", b.parameters.protectedFiles!.map(code))])));
  }
  const rest = describeGuardrails(guardrails);
  if (!everywhere.length || rest[0] !== describeGuardrails({})[0]) out.push(fold("factory-guardrails", "Factory guardrails", list("guardrails", rest)));
  out.push(fold("ladder-legend", "How confidence is calculated", el("p", LADDER_LEGEND)));
  return out;
}
