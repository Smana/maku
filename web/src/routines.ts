// SPDX-License-Identifier: Apache-2.0

import { syncQuery } from "./query";
import { api, SignInRequired } from "./api";
import { emptyState, loadingSkeleton, renderFetchError } from "./states";
import { span } from "./duration";
import { plural, timeText, usd } from "./format";
import { modeBadge, statePill, toneOf } from "./badges";
import { outLink } from "./links";
import { mountRoutineCatalog, type CatalogRoutine, type RoutineBreaker } from "./routine-catalog";
import { mountRoutineDetail } from "./routine-detail";
import { mountRoutineEditor } from "./routine-editor";
import { readersNote } from "./routine-actions";
import { routineRow, routineTable } from "./routine-table";
import type { RoutineCheck } from "./routine-words";
import { settingsFrame } from "./settings";
import { explain } from "./settings-api";
import type { ThemeController } from "./theme";

export interface RoutineSparklineDay {
  date: string;
  merged: number;
  closed: number;
  noOp: number;
  escalated: number;
}

export interface RoutineOverview {
  repository: string;
  routine: string;
  description?: string;
  mode: string;
  workflow?: string;
  dataClass?: string;
  probeKind?: string;
  cron?: string;
  paused: boolean;
  declarativePaused?: boolean;
  pausedReason?: string;
  pausedBy?: string;
  pausedAt?: string;
  maxOpenPRs: number;
  maxCostUSD: number;
  cooldown?: string;
  egress?: string[];
  repoPrompt?: boolean;
  uiWrite?: boolean;
  definedIn?: string;
  openCount: number;
  nextRunAt: string | null;
  on?: { event?: string }[];
  lastCheck?: RoutineCheck | null; // null: none yet; missing: a factory that does not say
  sparkline: RoutineSparklineDay[];
  rollingMerged: number;
  rollingClosed: number;
  rollingNoOp: number;
  mergeRate: number | null;
  usdPerMerged: number | null;
  promptEditURL: string;
  promptSHA?: string;
  skill?: string;
  breakerState: string;
  canWrite: boolean;
}

export interface RoutineTaskRun {
  name: string;
  createdAt: string;
  endedAt?: string;
  phase: string;
  reason?: string;
  roomRef?: string;
  prURL?: string;
  prNumber?: number;
  promptSHA?: string;
  promptSource?: string;
  requestedBy?: string;
  costUSD: number;
  outcome?: string;
}

export interface SkipRecord {
  slotKey?: string;
  at: string;
  reason: string;
}

export interface RoutineDetail extends RoutineOverview {
  defaultPrompt?: string;
  breaker?: RoutineBreaker;
  probeWorkflow?: string;
  probeArtifact?: string;
  probeFile?: string;
  probeAuthor?: string;
  oracleClass?: string;
  maxFindings?: number;
  requireConsecutive?: number;
  promptPath?: string;
  promptExists?: boolean;
  repoPromptText?: string;
  spec?: CatalogRoutine;
  repoEgress?: string[];
  upkeepDailyUSD?: number;
  runs: RoutineTaskRun[];
  skips: SkipRecord[];
}

export interface RoutineRunCreated {
  task: string;
  room: string;
  repository: string;
  routine: string;
  mode: string;
  requestedBy: string;
}

export type SparklineOutcome = "escalated" | "closed" | "merged" | "no-op" | "empty";

export function formatUSD(amount: number): string {
  return usd(amount * 1e6);
}

function parseGoDurationMs(raw: string): number | null {
  const s = raw.trim();
  if (!s) return null;
  const re = /(\d+(?:\.\d+)?)(ns|us|µs|μs|ms|s|m|h|d)/g;
  let totalMs = 0;
  let matchedLen = 0;
  for (const m of s.matchAll(re)) {
    if (m.index !== matchedLen) return null;
    matchedLen += m[0].length;
    const n = Number(m[1]);
    if (!Number.isFinite(n)) return null;
    switch (m[2]) {
      case "d": totalMs += n * 86_400_000; break;
      case "h": totalMs += n * 3_600_000; break;
      case "m": totalMs += n * 60_000; break;
      case "s": totalMs += n * 1_000; break;
      case "ms": totalMs += n; break;
      case "us":
      case "µs":
      case "μs": totalMs += n / 1_000; break;
      case "ns": totalMs += n / 1_000_000; break;
    }
  }
  return matchedLen === s.length ? totalMs : null;
}

export function formatCooldown(raw?: string): string {
  if (!raw || !raw.trim()) return "none";
  const trimmed = raw.trim();
  const ms = parseGoDurationMs(trimmed);
  if (ms === null) return trimmed;
  if (ms <= 0) return "none";
  if (ms < 1_000) return trimmed;
  return span(ms);
}

export function isRoutines(path: string): boolean {
  return /^\/routines(?:\/catalog|\/[^/]+\/[^/]+\/[^/]+(?:\/edit)?)?$/.test(path);
}

export function el<K extends keyof HTMLElementTagNameMap>(tag: K, text?: string, cls?: string): HTMLElementTagNameMap[K] {
  const node = document.createElement(tag);
  if (text !== undefined) node.textContent = text;
  if (cls) node.className = cls;
  return node;
}

export function link(href: string, text: string, cls?: string): HTMLAnchorElement {
  const a = el("a", text, cls);
  a.href = href;
  return a;
}

export function safeHTTPSURL(raw?: string): string | undefined {
  if (!raw) return undefined;
  try {
    const u = new URL(raw);
    return u.protocol === "https:" ? u.toString() : undefined;
  } catch {
    return undefined;
  }
}

export function externalLink(rawURL: string | undefined, text: string, cls?: string, ariaLabel?: string): HTMLAnchorElement | undefined {
  const safe = safeHTTPSURL(rawURL);
  if (!safe) return undefined;
  const a = outLink(text, safe, cls) as HTMLAnchorElement;
  if (ariaLabel) a.setAttribute("aria-label", `${ariaLabel} (opens in a new tab)`);
  return a;
}

export async function refusalCode(r: Response): Promise<string> {
  try {
    const body = (await r.json()) as { error?: unknown };
    if (typeof body.error === "string" && /^[a-z][a-z0-9_]{0,47}$/.test(body.error)) return body.error;
  } catch { /* non-JSON refusal */ }
  return `HTTP ${r.status}`;
}

const routineReasons: Record<string, string> = {
  mode_requires_phase2: "Selected mode is not enabled on this factory.",
  mode_widening: "Requested mode cannot widen the routine's configured mode.",
  invalid_mode: "Invalid run mode.",
  bad_idempotency_key: "Invalid idempotency key.",
  idempotency_conflict: "A different manual run already used that idempotency key.",
  kill_switch: "Factory kill switch is active.",
  repository_not_owned: "This factory does not own the repository.",
  routine_disabled: "This routine is disabled.",
  open_cap: "Open PR limit reached for this routine.",
  budget_exhausted: "Daily upkeep budget is exhausted.",
  probe_empty: "Probe found no actionable work.",
  probe_refused: "Probe findings were refused by strict validation.",
  prompt_invalid: "Routine prompt failed strict validation.",
  skill_missing: "Bound Agent Skill SKILL.md was not found on the repository's default branch.",
  skill_invalid: "Bound Agent Skill SKILL.md failed strict validation.",
  defined_twice: "This routine is already defined in Repository.spec.routines[] or schedules[].",
  over_routine: "Binding cannot widen the Routine's ceilings or dataClass.",
  missing_parameter: "A required routine parameter is missing.",
  parameter_twice: "A fill-once parameter is already set on the Routine and cannot be repeated in the binding.",
  missing_ref: "Referenced Routine does not exist in this factory.",
  invalid_binding: "Routine binding configuration is invalid.",
  not_a_maintainer: "Only a maintainer of this repository (with write access) may do this.",
  repository_permission: "GitHub write permission on this repository is required.",
  private_code_unacknowledged: "Private repository code must be acknowledged on the Repository before manual runs.",
  not_linked: "Link your GitHub account on the rooms page first.",
  bad_reason: "Pause reason must be 200 characters or fewer with no control characters.",
  routines_unavailable: "Routine controls are unavailable right now. Retry.",
  routine_state_unavailable: "Routine state store is unavailable right now. Retry.",
  tasks_unavailable: "Task history could not be read right now. Retry.",
  access_unverified: "GitHub access could not be verified right now. Retry.",
  link_unverified: "Your GitHub link could not be verified right now. Retry.",
  cross_origin: "Request origin was refused.",
  bad_repository: "Invalid repository name.",
  bad_routine: "Invalid routine name.",
  bad_json: "Request JSON is invalid or contains an unknown field.",
  unsupported_media_type: "Request must use Content-Type: application/json.",
  bad_window: "Digest window must be between 1d and 30d.",
  not_permitted: "Your account is not permitted to access routine controls.",
  not_found: "Routine not found, or not readable with your GitHub access.",
};

export function explainRoutineError(code: string): string {
  return routineReasons[code] ?? explain(code);
}

export function newIdempotencyKey(): string {
  if (typeof globalThis.crypto?.randomUUID === "function") {
    return globalThis.crypto.randomUUID();
  }
  return `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`;
}

// whole fills in what a factory left out, so that one odd routine costs its own cells and not the page.
function whole<T extends RoutineOverview>(r: T): T {
  return { ...r, repository: r.repository ?? "", routine: r.routine ?? "", mode: r.mode ?? "", sparkline: r.sparkline ?? [] };
}

export async function fetchRoutines(repo?: string, get: typeof fetch = fetch): Promise<RoutineOverview[]> {
  const path = repo ? `/api/routines?repo=${encodeURIComponent(repo)}` : "/api/routines";
  const r = await api(path, { credentials: "same-origin" }, get);
  if (!r.ok) throw new Error(await refusalCode(r));
  const body = (await r.json()) as { routines?: RoutineOverview[] };
  return (body.routines ?? []).filter(Boolean).map(whole);
}

export async function fetchRoutineDetail(owner: string, name: string, routine: string, get: typeof fetch = fetch): Promise<RoutineDetail> {
  const path = `/api/routines/${encodeURIComponent(owner)}/${encodeURIComponent(name)}/${encodeURIComponent(routine)}`;
  const r = await api(path, { credentials: "same-origin" }, get);
  if (!r.ok) throw new Error(await refusalCode(r));
  const d = whole((await r.json()) as RoutineDetail);
  return { ...d, runs: d.runs ?? [], skips: d.skips ?? [] };
}

export async function triggerRoutineRun(
  owner: string,
  name: string,
  routine: string,
  mode: string,
  get: typeof fetch = fetch,
  idempotencyKey = newIdempotencyKey(),
): Promise<RoutineRunCreated> {
  const path = `/api/routines/${encodeURIComponent(owner)}/${encodeURIComponent(name)}/${encodeURIComponent(routine)}/runs`;
  const payload = mode ? { idempotencyKey, mode } : { idempotencyKey };
  const r = await api(
    path,
    {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
    },
    get,
  );
  if (!r.ok) throw new Error(await refusalCode(r));
  return (await r.json()) as RoutineRunCreated;
}

// pauseState is what the answer says of the routine now; an answer without a body says nothing.
async function pauseState(r: Response): Promise<Partial<RoutineOverview>> {
  try { return ((await r.json()) ?? {}) as Partial<RoutineOverview>; } catch { return {}; }
}

export async function pauseRoutine(
  owner: string,
  name: string,
  routine: string,
  reason = "",
  get: typeof fetch = fetch,
): Promise<Partial<RoutineOverview>> {
  const path = `/api/routines/${encodeURIComponent(owner)}/${encodeURIComponent(name)}/${encodeURIComponent(routine)}/pause`;
  const body = JSON.stringify(reason ? { reason } : {});
  const r = await api(
    path,
    {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json" },
      body,
    },
    get,
  );
  if (!r.ok) throw new Error(await refusalCode(r));
  return pauseState(r);
}

export async function resumeRoutine(
  owner: string,
  name: string,
  routine: string,
  get: typeof fetch = fetch,
): Promise<Partial<RoutineOverview>> {
  const path = `/api/routines/${encodeURIComponent(owner)}/${encodeURIComponent(name)}/${encodeURIComponent(routine)}/resume`;
  const r = await api(
    path,
    {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json" },
      body: "{}",
    },
    get,
  );
  if (!r.ok) throw new Error(await refusalCode(r));
  return pauseState(r);
}

export function sparklineOutcome(day: RoutineSparklineDay): SparklineOutcome {
  if (day.escalated > 0) return "escalated";
  if (day.closed > 0) return "closed";
  if (day.merged > 0) return "merged";
  if (day.noOp > 0) return "no-op";
  return "empty";
}

export function sparklineSummaryText(days: RoutineSparklineDay[]): string {
  let merged = 0;
  let closed = 0;
  let escalated = 0;
  let noOp = 0;
  for (const d of days.slice(-14)) {
    merged += d.merged;
    closed += d.closed;
    escalated += d.escalated;
    noOp += d.noOp;
  }
  const parts: string[] = [];
  if (merged > 0) parts.push(`${merged} merged`);
  if (closed > 0) parts.push(`${closed} closed`);
  if (escalated > 0) parts.push(`${escalated} escalated`);
  if (noOp > 0) parts.push(`${noOp} no-op`);
  return parts.length > 0 ? parts.map((p) => p.replace(" ", "\u00a0")).join(" · ") : "No runs in 14 days";
}

export function renderSparklineLegend(): HTMLElement {
  const ul = el("ul", undefined, "routine-spark-legend");
  ul.setAttribute("aria-label", "14-day outcome legend");
  for (const [outcome, label] of [
    ["merged", "Merged"],
    ["closed", "Closed"],
    ["escalated", "Escalated"],
    ["no-op", "No-op"],
    ["empty", "Idle"],
  ] as const) {
    const li = el("li");
    const swatch = el("span", undefined, "spark-day");
    swatch.dataset.outcome = outcome;
    swatch.setAttribute("aria-hidden", "true");
    li.append(swatch, el("span", label));
    ul.append(li);
  }
  return ul;
}

export function renderSparkline(days: RoutineSparklineDay[]): HTMLElement {
  const normalized = days.slice(-14);
  const list = el("ol", undefined, "routine-sparkline");
  list.setAttribute("aria-label", `14-day outcomes: ${sparklineSummaryText(normalized)}`);
  for (const d of normalized) {
    const li = el("li", undefined, "spark-day");
    const out = sparklineOutcome(d);
    li.dataset.outcome = out;
    const detail = `${d.date}: ${d.merged} merged, ${d.closed} closed, ${d.noOp} no-op, ${d.escalated} escalated`;
    li.title = detail;
    li.setAttribute("aria-label", detail);
    list.append(li);
  }
  return list;
}

export function routineState(r: Pick<RoutineOverview, "mode" | "paused" | "breakerState">): string {
  if (r.mode === "disabled") return "disabled";
  if (r.paused) return "paused";
  if (r.breakerState === "half_open") return "half_open";
  return "active";
}

export function formatStateLabel(state: string): string {
  if (state === "half_open") return "half-open";
  return state;
}

export function timeElement(iso: string | null | undefined): HTMLElement | string {
  if (!iso) return "—";
  return timeText(iso);
}

export function formatMergeRate(r: RoutineOverview): string {
  if (r.mergeRate === null || r.mergeRate === undefined) return "—";
  return `${Math.round(r.mergeRate * 100)}% · ${r.rollingMerged}/${r.rollingMerged + r.rollingClosed}`;
}

export function formatUSDPerMerged(r: RoutineOverview): string {
  if (r.usdPerMerged === null || r.usdPerMerged === undefined) return "—";
  return formatUSD(r.usdPerMerged);
}

export function renderRoutineMetrics(r: RoutineOverview): HTMLElement {
  const dl = el("dl", undefined, "routine-metrics");
  const add = (label: string, value: string | Node) => {
    const row = el("div", undefined, "routine-metric");
    row.append(el("dt", label), el("dd"));
    row.lastElementChild!.append(value);
    dl.append(row);
  };
  add("Merge rate", formatMergeRate(r));
  add("Cost per merge", formatUSDPerMerged(r));
  add("Open pull requests", `${r.openCount ?? "—"} of ${r.maxOpenPRs ?? "—"}`);
  add("Next check", timeElement(r.nextRunAt));
  return dl;
}

// renderRoutineFlags is what is out of the ordinary: a routine that runs as usual has none.
export function renderRoutineFlags(r: RoutineOverview): HTMLElement[] {
  const out: HTMLElement[] = [];
  const st = routineState(r);
  const breaker = r.breakerState || "ok";
  if (st === "paused" || st === "half_open") out.push(statePill(formatStateLabel(st), toneOf(st)));
  if (breaker === "paused" || breaker === "tripped") out.push(statePill("Too few merges", "bad", "Paused after too many runs that did not merge"));
  const why = (r.pausedReason ?? "").trim().replace(/^paused\s*[:\-–—]\s*/i, "");
  if (r.paused && why && !["paused", "manual", "declarative"].includes(why.toLowerCase())) {
    const e = el("span", why, "routine-paused-reason");
    e.setAttribute("aria-label", `Pause reason: ${why}`);
    out.push(e);
  }
  return out;
}

export function renderRoutineBadges(r: RoutineOverview): HTMLElement {
  const wrap = el("div", undefined, "routine-badges");
  if (r.mode) wrap.append(modeBadge(r.mode));
  if (routineState(r) === "active") wrap.append(statePill("active", toneOf("active")));
  wrap.append(...renderRoutineFlags(r));
  return wrap;
}

function attentionRank(r: RoutineOverview): number {
  if (r.breakerState === "paused" || r.breakerState === "tripped") return 0;
  if (r.paused) return 1;
  if (r.breakerState === "half_open") return 2;
  if (r.mode === "disabled") return 4;
  return 3;
}

export function sortRoutinesByAttention(list: RoutineOverview[]): RoutineOverview[] {
  return [...list].sort((a, b) => {
    const diff = attentionRank(a) - attentionRank(b);
    if (diff !== 0) return diff;
    const repoCmp = a.repository.localeCompare(b.repository);
    if (repoCmp !== 0) return repoCmp;
    return a.routine.localeCompare(b.routine);
  });
}

function noRoutine(app: HTMLElement, get: typeof fetch, theme?: ThemeController): void {
  settingsFrame(app, "Routine not found", "/routines", theme, get, { crumbs: [{ label: "Routines", href: "/routines" }, { label: "Not found" }] })
    .append(emptyState({ title: "No such routine", body: "The address names no routine." }));
}

async function mountOverview(app: HTMLElement, get: typeof fetch, theme?: ThemeController, search = ""): Promise<void> {
  const main = settingsFrame(app, "Routines", "/routines", theme, get);
  const body = el("div", undefined, "routines-body");
  main.append(body);

  const initParams = new URLSearchParams(search);
  let selectedRepo = initParams.get("repo") ?? "";
  let selectedState = initParams.get("state") ?? "";
  let selectedMode = initParams.get("mode") ?? "";
  let searchQuery = initParams.get("q") ?? "";

  const load = async () => {
    body.replaceChildren(loadingSkeleton("Loading routines"));
    let routines: RoutineOverview[];
    try {
      routines = await fetchRoutines(undefined, get);
    } catch (e) {
      if (e instanceof SignInRequired) {
        body.replaceChildren(el("p", "Signed out.", "notice"));
        return;
      }
      body.replaceChildren(renderFetchError(explainRoutineError(e instanceof Error ? e.message : String(e)), () => void load()));
      return;
    }

    const catalogCTA = link("/routines/catalog", "Browse catalog", "routine-catalog-cta");

    if (routines.length === 0) {
      const toolbar = el("div", undefined, "routines-toolbar");
      toolbar.append(catalogCTA);
      const emptyCard = el("section", undefined, "routines-empty-card");
      emptyCard.append(
        el("h2", "No routines configured yet"),
        el("p", "Upkeep routines run scheduled maintenance (dead links, doc drift, failing Renovate PRs, CI findings) inside bounded cost and PR caps."),
        el("p", "Browse the starter catalog to bind a routine to one of your repositories."),
      );
      body.replaceChildren(toolbar, emptyCard);
      return;
    }

    const ordered = sortRoutinesByAttention(routines);
    const repos = [...new Set(ordered.map((r) => r.repository))].sort();
    const modes = [...new Set(["propose", "draft", "pr", "disabled", ...ordered.map((r) => r.mode)])];

    const filters = el("div", undefined, "routines-filters");
    const searchInput = el("input");
    searchInput.type = "search";
    searchInput.name = "search";
    searchInput.autocomplete = "off";
    searchInput.placeholder = "Search routines or repos…";
    searchInput.setAttribute("aria-label", "Search routines");
    searchInput.value = searchQuery;

    const repoSelect = el("select");
    repoSelect.name = "repository";
    repoSelect.setAttribute("aria-label", "Filter by repository");
    const allRepoOpt = el("option", "All repositories");
    allRepoOpt.value = "";
    repoSelect.append(allRepoOpt);
    for (const repo of repos) {
      const opt = el("option", repo);
      opt.value = repo;
      repoSelect.append(opt);
    }
    repoSelect.value = repos.includes(selectedRepo) ? selectedRepo : "";

    const stateSelect = el("select");
    stateSelect.name = "state";
    stateSelect.setAttribute("aria-label", "Filter by state");
    for (const [val, label] of [
      ["", "All states"],
      ["active", "active"],
      ["paused", "paused"],
      ["breaker_paused", "too few merges"],
      ["half_open", "half-open"],
      ["disabled", "disabled"],
    ] as const) {
      const opt = el("option", label);
      opt.value = val;
      stateSelect.append(opt);
    }
    stateSelect.value = selectedState;

    const modeSelect = el("select");
    modeSelect.name = "mode";
    modeSelect.setAttribute("aria-label", "Filter by mode");
    const allModeOpt = el("option", "All modes");
    allModeOpt.value = "";
    modeSelect.append(allModeOpt);
    for (const m of modes) {
      const opt = el("option", m);
      opt.value = m;
      modeSelect.append(opt);
    }
    modeSelect.value = modes.includes(selectedMode) ? selectedMode : "";

    const countEl = el("span", "", "routines-filter-count");
    countEl.setAttribute("aria-live", "polite");

    filters.append(searchInput, repoSelect, stateSelect, modeSelect, countEl, catalogCTA);

    const list = el("section", undefined, "routines-list");
    const rows = ordered.map((r) => routineRow(r, get));

    const emptyMsg = el("div", undefined, "routines-empty");
    const clearBtn = el("button", "Clear filters");
    clearBtn.type = "button";
    clearBtn.dataset.act = "clear-filters";
    emptyMsg.append(el("span", "No routines match the selected filters."), clearBtn);
    emptyMsg.hidden = true;
    const who = readersNote(ordered);
    if (who) list.append(el("p", who, "routine-readers"));
    list.append(routineTable(rows), emptyMsg);

    const applyFilters = (pushURL = true) => {
      selectedRepo = repoSelect.value;
      selectedState = stateSelect.value;
      selectedMode = modeSelect.value;
      searchQuery = searchInput.value;
      const words = searchQuery.trim().toLowerCase().split(/\s+/).filter(Boolean);
      let visible = 0;
      for (const c of rows) {
        const matchesState =
          !selectedState ||
          (selectedState === "breaker_paused"
            ? c.dataset.breaker === "paused" || c.dataset.breaker === "tripped"
            : c.dataset.state === selectedState);
        const matchesSearch = words.length === 0 || words.every((w) => (c.dataset.search ?? "").includes(w));
        const show =
          (!selectedRepo || c.dataset.repository === selectedRepo) &&
          matchesState &&
          (!selectedMode || c.dataset.mode === selectedMode) &&
          matchesSearch;
        c.hidden = !show;
        if (show) visible++;
      }
      countEl.textContent = `${visible} of ${plural(rows.length, "routine")}`;
      emptyMsg.hidden = visible > 0;
      if (pushURL) {
        syncQuery({ repo: selectedRepo, state: selectedState, mode: selectedMode, q: searchQuery.trim() });
      }
    };

    clearBtn.onclick = () => {
      searchInput.value = "";
      repoSelect.value = "";
      stateSelect.value = "";
      modeSelect.value = "";
      applyFilters();
      searchInput.focus();
    };
    searchInput.oninput = () => applyFilters();
    searchInput.onkeydown = (e) => {
      if (e.key === "Escape" && searchInput.value) {
        searchInput.value = "";
        applyFilters();
      }
    };
    repoSelect.onchange = () => applyFilters();
    stateSelect.onchange = () => applyFilters();
    modeSelect.onchange = () => applyFilters();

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

    body.replaceChildren(filters, list, renderSparklineLegend());
    applyFilters(false);
  };

  await load();
}

export async function mountRoutines(
  app: HTMLElement,
  path: string,
  get: typeof fetch = fetch,
  theme?: ThemeController,
  search = typeof location !== "undefined" ? location.search : "",
): Promise<void> {
  if (path === "/routines") {
    return mountOverview(app, get, theme, search);
  }
  if (path === "/routines/catalog") {
    return mountRoutineCatalog(app, get, theme);
  }
  const editMatch = path.match(/^\/routines\/([^/]+)\/([^/]+)\/([^/]+)\/edit$/);
  if (editMatch) {
    let owner: string;
    let name: string;
    let routine: string;
    try {
      owner = decodeURIComponent(editMatch[1]);
      name = decodeURIComponent(editMatch[2]);
      routine = decodeURIComponent(editMatch[3]);
    } catch {
      return noRoutine(app, get, theme);
    }
    return mountRoutineEditor(app, owner, name, routine, get, theme, search);
  }
  const m = path.match(/^\/routines\/([^/]+)\/([^/]+)\/([^/]+)$/);
  if (m) {
    let owner: string;
    let name: string;
    let routine: string;
    try {
      owner = decodeURIComponent(m[1]);
      name = decodeURIComponent(m[2]);
      routine = decodeURIComponent(m[3]);
    } catch {
      return noRoutine(app, get, theme);
    }
    return mountRoutineDetail(app, owner, name, routine, get, theme);
  }
}
