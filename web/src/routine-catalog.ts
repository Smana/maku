// SPDX-License-Identifier: Apache-2.0

import { readQuery, syncQuery } from "./query";
import { emptyState, loadingSkeleton, renderFetchError } from "./states";
import { api, SignInRequired } from "./api";
import {
  el,
  explainRoutineError,
  formatCooldown,
  formatUSD,
  link,
  refusalCode,
} from "./routines";
import { ROUTINE_DEFAULTS } from "./routine-defaults";
import { modeBadge, statePill } from "./badges";
import { plural } from "./format";
import { settingsFrame } from "./settings";
import type { ThemeController } from "./theme";

export interface RoutineBreaker {
  window: number;
  minSamples: number;
  minMergeRate: number;
  maxConsecutiveClosed: number;
  maxConsecutiveFailures: number;
}

export interface CatalogConsumer {
  repository: string;
  mode: string;
  paused: boolean;
}

export interface CatalogRoutine {
  name: string;
  description?: string;
  catalog: boolean;
  workflow?: string;
  dataClass?: string;
  defaultPrompt?: string;
  probeKind: string;
  requireConsecutive?: number;
  maxFindings?: number;
  requires?: string[];
  maxOpenPRs: number;
  maxCostUSD: number;
  cooldown?: string;
  breaker: RoutineBreaker;
  protectedPaths?: string[];
  egress?: string[];
  probeWorkflow?: string;
  probeArtifact?: string;
  probeFile?: string;
  probeAuthor?: string;
  probeTitlePrefix?: string;
  oracleClass?: string;
  consumerCount: number;
  consumers: CatalogConsumer[];
}

export interface CatalogRepoCapability {
  repository: string;
  canWrite: boolean;
  egress?: string[];
  boundRoutines: string[];
}

export interface RoutineCatalogResponse {
  routines: CatalogRoutine[];
  repositories: string[];
  capabilities: CatalogRepoCapability[];
  uiWrite: boolean;
  upkeepDailyUSD: number;
}

export async function fetchRoutineCatalog(get: typeof fetch = fetch): Promise<RoutineCatalogResponse> {
  const r = await api("/api/routines/catalog", { credentials: "same-origin" }, get);
  if (!r.ok) throw new Error(await refusalCode(r));
  return (await r.json()) as RoutineCatalogResponse;
}

function editHrefFor(repo: string, routine: string): string {
  const [owner = "", name = ""] = repo.split("/");
  return `/routines/${encodeURIComponent(owner)}/${encodeURIComponent(name)}/${encodeURIComponent(routine)}/edit?from=catalog`;
}

const PARAM_LABELS: Record<string, string> = {
  oracleClass: "Merge policy",
  probeWorkflow: "CI workflow",
  probeArtifact: "CI artifact",
  probeFile: "Findings file",
  probeAuthor: "Pull request author",
};

export function humanizeRoutineParam(key: string): string {
  return PARAM_LABELS[key] ?? key;
}

const LOOKS_AT: Record<string, string> = {
  "actions-findings": "findings a CI workflow uploads",
  "dead-links": "links that a merge policy's check found broken",
  "renovate-red": "dependency pull requests whose checks fail",
  issues: "open issues",
  none: "nothing first: it starts a task every time",
};

// probeWords is what a routine looks at before it starts anything.
export const probeWords = (kind: string): string => LOOKS_AT[kind] ?? kind;

// differences lists what a routine sets otherwise than the factory's defaults, and nothing else.
export function differences(r: CatalogRoutine): [string, string][] {
  const d = ROUTINE_DEFAULTS;
  const b = { ...d.breaker, ...r.breaker };
  const out: [string, string | false | undefined][] = [
    ["Workflow", r.workflow],
    ["Data class", r.dataClass],
    ["Open pull requests at once", r.maxOpenPRs !== d.maxOpenPRs && String(r.maxOpenPRs)],
    ["Findings per task", (r.maxFindings ?? d.maxFindings) !== d.maxFindings && String(r.maxFindings)],
    ["Same finding in a row", (r.requireConsecutive ?? d.requireConsecutive) !== d.requireConsecutive && plural(r.requireConsecutive ?? 1, "CI run")],
    ["Wait after a closed pull request", formatCooldown(r.cooldown) !== "none" && formatCooldown(r.cooldown)],
    ["Package registries", r.egress?.join(", ")],
    ["Never touches", r.protectedPaths?.join(", ")],
    ["CI workflow", r.probeWorkflow],
    ["CI artifact", r.probeArtifact !== d.probeArtifact && r.probeArtifact],
    ["Findings file", r.probeFile !== d.probeFile && r.probeFile],
    [r.probeKind === "issues" ? "Issue author" : "Pull request author", r.probeAuthor],
    ["Issue title starts with", r.probeTitlePrefix],
    ["Merge policy", r.oracleClass],
    ["Pauses when fewer merge than", b.minMergeRate !== d.breaker.minMergeRate && `${Math.round(b.minMergeRate * 100)}%`],
    ["Counted over", (b.window !== d.breaker.window || b.minSamples !== d.breaker.minSamples) && `the last ${plural(b.window, "pull request")}, from ${b.minSamples} on`],
    ["Pauses after closed in a row", b.maxConsecutiveClosed !== d.breaker.maxConsecutiveClosed && String(b.maxConsecutiveClosed)],
    ["Pauses after failed in a row", b.maxConsecutiveFailures !== d.breaker.maxConsecutiveFailures && String(b.maxConsecutiveFailures)],
  ];
  return out.filter((e): e is [string, string] => Boolean(e[1]));
}

function catalogRow(r: CatalogRoutine): { row: HTMLElement; syncRepo: (repo: string, cap?: CatalogRepoCapability) => void } {
  const row = el("li", undefined, "routine-catalog-row");
  row.dataset.routine = r.name;
  row.dataset.search = `${r.name} ${r.description ?? ""} ${r.probeKind ?? ""} ${r.workflow ?? ""}`.toLowerCase();

  const what = el("div", undefined, "routine-catalog-what");
  what.append(el("h2", r.name, "routine-catalog-title"));
  if (!r.catalog) what.append(el("span", "Written for this install", "routine-repo"));
  if (r.description) what.append(el("p", r.description, "routine-desc"));

  const facts = el("dl", undefined, "routine-catalog-facts");
  const fact = (dl: HTMLElement, label: string, value: string) => {
    const pair = el("div");
    pair.append(el("dt", label), el("dd", value));
    dl.append(pair);
  };
  fact(facts, "Needs", r.requires?.length ? r.requires.map(humanizeRoutineParam).join(", ") : "Nothing");
  fact(facts, "Cost limit per run", formatUSD(r.maxCostUSD));

  const act = el("div", undefined, "routine-catalog-act");
  const more = el("details", undefined, "routine-catalog-details");
  const summary = el("summary", "Details");
  summary.setAttribute("aria-label", `Details of ${r.name}`);
  const dl = el("dl", undefined, "routine-catalog-facts");
  fact(dl, "Looks at", probeWords(r.probeKind || "none"));
  for (const [label, value] of differences(r)) fact(dl, label, value);
  if (r.consumers?.length) {
    fact(dl, "Already on", r.consumers.map((c) => `${c.repository} (${modeBadge(c.mode).textContent}${c.paused ? ", paused" : ""})`).join(", "));
  }
  more.append(summary, dl, el("p", "What is not listed here is at the factory's default.", "routine-editor-hint"));
  if (r.defaultPrompt) more.append(el("h3", "Instructions"), el("pre", r.defaultPrompt, "routine-prompt-text"));
  row.append(what, facts, act, more);

  const syncRepo = (repo: string, cap?: CatalogRepoCapability) => {
    act.replaceChildren();
    if (!repo) return;
    const on = Boolean(cap?.boundRoutines?.includes(r.name));
    const label = !cap?.canWrite ? "View" : on ? "Configure" : "Enable";
    const a = link(editHrefFor(repo, r.name), label, label === "Enable" ? "routine-catalog-enable" : "routine-configure-link");
    a.dataset.act = "enable";
    a.setAttribute("aria-label", `${label} ${r.name} on ${repo}`);
    act.append(a);
    if (on) act.append(statePill("on", "ok", `Already on in ${repo}`));
  };
  return { row, syncRepo };
}

export async function mountRoutineCatalog(
  app: HTMLElement,
  get: typeof fetch = fetch,
  theme?: ThemeController,
): Promise<void> {
  const main = settingsFrame(app, "Routine catalog", "/routines/catalog", theme, get);
  const notice = el("p", "", "routine-notice");
  notice.setAttribute("role", "status");
  notice.setAttribute("aria-live", "polite");
  const body = el("div", undefined, "routine-catalog-body");
  main.append(notice, body);

  const load = async () => {
    body.replaceChildren(loadingSkeleton("Loading the catalog"));
    let resp: RoutineCatalogResponse;
    try {
      resp = await fetchRoutineCatalog(get);
    } catch (e) {
      if (e instanceof SignInRequired) {
        body.replaceChildren(el("p", "Signed out.", "notice"));
        return;
      }
      body.replaceChildren(renderFetchError(explainRoutineError(e instanceof Error ? e.message : String(e)), () => void load()));
      return;
    }

    const capByRepo = new Map<string, CatalogRepoCapability>();
    for (const cap of resp.capabilities ?? []) {
      capByRepo.set(cap.repository, cap);
    }

    const controls = el("section", undefined, "routine-catalog-controls");
    const pickerRow = el("div", undefined, "routine-catalog-picker");
    const pickerLabel = el("label", undefined, "routine-catalog-picker");
    pickerLabel.append(el("span", "Repository", "routine-spec-label"));
    const repoSelect = el("select");
    repoSelect.name = "targetRepository";

    if (resp.repositories.length === 0) {
      const opt = el("option", "No readable repositories");
      opt.value = "";
      repoSelect.append(opt);
      repoSelect.disabled = true;
    } else {
      for (const repo of resp.repositories) {
        const opt = el("option", repo);
        opt.value = repo;
        repoSelect.append(opt);
      }
    }
    if (resp.repositories.includes(readQuery("repo"))) repoSelect.value = readQuery("repo");
    pickerLabel.append(repoSelect);

    const searchInput = el("input", undefined, "routine-catalog-search");
    searchInput.type = "search";
    searchInput.name = "catalogSearch";
    searchInput.autocomplete = "off";
    searchInput.placeholder = "Filter catalog routines…";
    searchInput.setAttribute("aria-label", "Filter catalog routines");

    searchInput.value = readQuery("q");
    pickerRow.append(pickerLabel, searchInput);

    const repoStatus = el("p", "", "routine-catalog-repo-status");
    repoStatus.setAttribute("aria-live", "polite");
    controls.append(pickerRow, repoStatus);

    const updateRepoStatus = () => {
      const repo = repoSelect.value;
      if (!repo) {
        repoStatus.textContent = "No readable repositories are configured.";
        return;
      }
      const say = capByRepo.get(repo)?.canWrite
        ? resp.uiWrite ? "You can enable a routine here." : "You get a YAML change to commit when you enable a routine here."
        : "You can look, not enable, here: that takes a maintainer with write access.";
      repoStatus.textContent = `${say} All routines together may spend ${formatUSD(resp.upkeepDailyUSD)} a day.`;
    };

    if (resp.routines.length === 0) {
      updateRepoStatus();
      body.replaceChildren(controls, emptyState({ title: "No routine in the catalog", body: "This factory has no routine to enable. A routine is a Routine object in the install's configuration." }));
      return;
    }

    const list = el("ul", undefined, "routine-catalog-list");
    const rows = resp.routines.map(catalogRow);
    const syncRepo = () => rows.forEach((c) => c.syncRepo(repoSelect.value, capByRepo.get(repoSelect.value)));
    syncRepo();
    list.append(...rows.map((c) => c.row));

    const emptyMsg = el("div", undefined, "routines-empty");
    const clearBtn = el("button", "Clear filter");
    clearBtn.type = "button";
    emptyMsg.append(el("span", "No catalog routines match your search."), clearBtn);
    emptyMsg.hidden = true;

    const applySearch = () => {
      syncQuery({ q: searchInput.value.trim() });
      const words = searchInput.value.trim().toLowerCase().split(/\s+/).filter(Boolean);
      let visible = 0;
      for (const c of rows) {
        const show = words.length === 0 || words.every((w) => (c.row.dataset.search ?? "").includes(w));
        c.row.hidden = !show;
        if (show) visible++;
      }
      emptyMsg.hidden = visible > 0;
      list.hidden = visible === 0;
    };

    clearBtn.onclick = () => {
      searchInput.value = "";
      applySearch();
      searchInput.focus();
    };
    searchInput.oninput = applySearch;
    searchInput.onkeydown = (e) => {
      if (e.key === "Escape" && searchInput.value) {
        searchInput.value = "";
        applySearch();
      }
    };

    const slashHandler = (e: KeyboardEvent) => {
      if (!searchInput.isConnected) {
        document.removeEventListener("keydown", slashHandler);
        return;
      }
      if (e.key !== "/" || e.ctrlKey || e.metaKey || e.altKey) return;
      const t = e.target;
      if (t instanceof HTMLElement && (["INPUT", "TEXTAREA", "SELECT"].includes(t.tagName) || t.isContentEditable)) return;
      e.preventDefault();
      searchInput.focus();
    };
    document.addEventListener("keydown", slashHandler);

    repoSelect.onchange = () => {
      syncQuery({ repo: repoSelect.value });
      updateRepoStatus();
      syncRepo();
    };
    updateRepoStatus();
    applySearch();

    body.replaceChildren(controls, list, emptyMsg);
  };

  await load();
}
