// SPDX-License-Identifier: Apache-2.0

// The settings pages (merge policy stage 6, policyManagement.promotion): each repository's merge
// classes with their promotion evidence, the promotion request and its records, and operator
// exceptions. The broker decides every write (MP17): this page shows what it answers, and a
// button it hides is only a convenience. Every value is written as text.

import { renderFetchError } from "./controls";
import { SignInRequired } from "./api";
import { classCard, READING } from "./class-card";
import type { Sentence } from "./sentence";
import { cleanCount, conditionWords, blockerActions, explain, fileLine, moveLine, policyFile, LADDER_LEGEND, policyState, post, read, servingStatus, timeText, trackRecord } from "./settings-api";
import { policyPage, policiesTable, type PolicyReport } from "./policy-page";
import { bindingEditor } from "./binding-editor";
import type { PolicyFile } from "./policy-editor";
import { describeGuardrails, modeMeaning } from "./policy-describe";
import { filterField } from "./filter";
import { trackPinned } from "./pinned";
import { decisionCounts, recentDecisions, ruleOffered, type Recent } from "./decisions";
import { REASONS } from "./reasons";
import { mountBrand } from "./brand";
import { fetchInstall, type InstallBrokerEnv, type InstallFactoryEnv, type InstallInfo } from "./install-banner";
import { ensureSkipLink, mountPrimaryNav, mountSystemLink, type NavSection } from "./settingslink";
import { approvalRuleHref, repoPath } from "./summary";
import { mountThemeButton, type ThemeController } from "./theme";

export type { InstallBrokerEnv, InstallFactoryEnv, InstallInfo };

export interface Step { merges: number; maxBad: number; reached: boolean }
export interface Reviewer { model: string; mergedUnchanged: number; changed: number }
// GenerationCount is one policy generation's share of the shadow decisions, or, before, the share
// decided before the class was bound (Q6).
export interface GenerationCount { generation?: number; before?: boolean; mergedUnchanged: number; changed: number }
// Rate is one measured error rate: worst is its upper bound, absent under five decisions.
export interface Rate { right: number; wrong: number; worst?: number }
// WrongCall is a decision found wrong: how, and when.
export interface WrongCall { pullRequest: number; kind: string; at: string }
export interface Evidence {
  shadow: { mergedUnchanged: number; changed: number; reverted: number; reported?: number; audited?: number; autoMerged: number; drill: number; reviewers: Reviewer[] | null; byGeneration?: GenerationCount[]; unknownVersion?: number; closed?: number };
  clean: number; bad: number; immature: number; pending: number;
  bound: number; budget: number; widen: boolean; ladder: Step[];
  drill: string; minimum: number; eligible: boolean; blockers?: string[];
  // Why the factory would refuse the binding live (live_refused).
  refusal?: string;
  pace?: number; etaWeeks?: number;
  // The two measured rates, never added up: what maintainers decided, and what became of the merges
  // nobody decided. Absent from a factory that predates them.
  agreement?: Rate; outcome?: Rate;
  // The last wrong call: clean counts the agreed decisions merged since.
  wrong?: WrongCall;
  // The pull requests that may hide a wrong call, since who changed them is unread.
  unread?: number[];
  // The live merges: all of them, those whose monitor window closed (conclusive), and the wrong calls.
  outcomes?: { merges: number; mature?: number; conclusive: number; bad: number; alone?: number; unattended?: { quiet: number } };
}
export interface Proposal { path: string; line: number; file: string; editURL: string }
// evidence is absent while the factory reads it: never read yet, or the class was added since.
// meaning is the factory's sentence for this repository's binding (correctness signals CS7).
// reason says why the served mode is below the written one: relaxed, demoted by a relaxing edit (D10).
export interface ClassReport { class: string; source: string; mode: string; reason?: string; evidence?: Evidence; proposal?: Proposal; unproposed?: string; meaning?: Sentence }
export interface Condition { type: string; status: "True" | "False" | "Unknown" | string; reason?: string; message?: string }
// A binding's parameters, as Repository.spec.mergePolicies holds them (B4).
export interface Binding {
  name: string; mode: string; allowedFiles?: string[]; companionFiles?: string[]; requiredLabel?: string; oracleWorkflow?: string;
  proofCheck?: string; proofWorkflow?: string;
  holdoutChecks?: string[]; protectedFiles?: string[]; requiresApproval?: { changedFiles: string[] }[];
  maxPatchFiles?: number; maxModifiedLines?: number; maxPerDay?: number;
}
// One binding of a bound repository, as the report gives it (B16).
export interface BindingView { name: string; mode: string; policyGeneration?: number; parameters: Binding; accepted: boolean; reason?: string }
export interface BindingStatus { name: string; mode?: string; policyGeneration?: number; accepted: boolean; reason?: string; message?: string; liveClass?: string; lastDecision?: string; lastDecisionAt?: string }
// A promotion pull request the factory opened on the repository's own file (RP11): its state is the factory's.
export interface PromotionIntent {
  class: string; kind: string; pullRequest?: number; branch: string; head: string; want: string;
  openedBy: string; requestedBy?: string; threshold?: number; openedAt: string; state: string; reason?: string; liftedHash?: string;
}
// A bound repository's Repository object as the factory reads it (B10).
export interface RepositoryStatus {
  namespace: string; generation: number;
  status: { observedGeneration?: number; authority?: string; conditions?: Condition[]; classes?: BindingStatus[];
    merge?: Record<string, unknown>; mergeDefaulted?: string[]; promotions?: PromotionIntent[] };
}
export interface Report {
  repository: string; minimum: number; policyError?: string; classes: ClassReport[]; readAt: string;
  evidenceAt?: string; evidenceError?: string;
  // The repository's hardening readiness (H5), present at hardening mode audit or above.
  hardening?: Readiness;
  file?: string; filePath?: string; policy?: PolicyFile; factory: string; defaultBranch: string; harnessProfiles: string[] | null; adoptedProfiles?: string[] | null;
  guardrails: Record<string, unknown>;
  // Set when the repository is served from its Repository's bindings (B3, B16): the object's name,
  // its manifest and the file name to save it under, its status, and each binding.
  repositoryObject?: string; repositoryManifest?: string; repositoryManifestPath?: string; repositoryStatus?: RepositoryStatus;
  bindings?: BindingView[];
}

// One repository's hardening readiness: hardened, and the facts that do not hold.
export interface Readiness { repository: string; hardened: boolean; missing?: string[]; drill?: string }

// hardeningLine is the repository's readiness as one sentence (H5). The page shows a reader ready,
// not ready or error only: which facts are missing stays on the operators' route.
export function hardeningLine(h: Readiness): string {
  if (h.missing?.includes("error")) return "Hardening readiness could not be read just now.";
  if (h.hardened) return "Hardened: every readiness fact holds.";
  return "Not hardened: an operator can see which readiness facts are missing.";
}

export interface Step2 { row: string; status: string; detail?: string }
export interface Decision {
  at: string; head: string; class: string; verdict: string; reason: string; steps: Step2[]; revisions: Step2[];
  commentURL: string; policyURL: string;
}
export interface Timeline { repository: string; pullRequest: number; decisions: Decision[]; unread?: string[] }
export interface Promotion {
  id: string; repository: string; class: string; threshold: number; exceptionId?: string;
  requestedBy: string; requestedAt: string; state: string; pullRequest?: number; pullRequestURL?: string; branch?: string; closedBy?: string;
}
export interface Exception {
  id: string; repository: string; class: string; minimum: number; justification: string;
  requestedBy: string; requestedAt: string; state: string; decidedBy?: string; note?: string; expiresAt?: string;
}
// The factory's catalogue of what a repository offers at intake: the classes it offers and how each
// merges, and the workflows (profiles) every class may run, the repository's default named (WF4).
// Null on a page when the factory could not be asked: the rest of the page still reads.
export interface CatalogueClass {
  name: string; description: string; mode: string; ceilingUSD: number;
}
export interface CatalogueProfile {
  template: string; roles: string[] | null; tier: string; checks: boolean; testFirst: boolean; loop: string;
  description: string; offered: boolean; notOffered?: string;
  ceilingUSD?: number; stepUp?: string; stepUpCeilingUSD?: number; path?: string[];
  escalation?: { outOfBudget?: string; notConverged?: string } | null;
}
export interface Catalogue {
  repository: string; evaluation: { mode: string; controlPercent: number }; approveToMerge: boolean; maintainer: boolean;
  classes: CatalogueClass[]; defaultWorkflow: string; profiles: Record<string, CatalogueProfile>;
}
export interface RepositoryPage {
  report: Report; promotions: Promotion[]; exceptions: Exception[];
  you: { login: string; maintainer: boolean; operator: boolean };
  catalogue?: Catalogue | null;
  policySpecs?: Record<string, Record<string, unknown>>;
  recent?: Recent;
  recentUnavailable?: boolean;
}

// canonicalPath maps legacy /settings* bookmarks to canonical /system and /policies* paths, or null.
export function canonicalPath(path: string): string | null {
  if (path === "/settings") return "/system";
  if (path === "/settings/merge-policies") return "/policies";
  if (path.startsWith("/settings/merge-policies/")) return `/policies/${path.slice("/settings/merge-policies/".length)}`;
  if (path === "/settings/evidence") return "/policies/evidence";
  if (path === "/settings/approval-memory") return "/policies/approval-memory";
  return null;
}

// The routes this module answers, as the broker serves them (canonical + legacy aliases).
export function isSettings(path: string): boolean {
  const target = canonicalPath(path) ?? path;
  return target === "/system"
    || /^\/policies(\/evidence|\/[^/]+\/[^/]+(\/decisions\/[0-9]+)?)?$/.test(target);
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

export type StateTone = "ok" | "warn" | "bad" | "muted" | "info";

// statePill renders a Word-and-Colour state badge (.state-pill[data-tone=...]).
export function statePill(text: string, tone: StateTone, title?: string): HTMLSpanElement {
  const s = el("span", text, "state-pill");
  s.dataset.tone = tone;
  if (title) s.title = title;
  return s;
}

// breadcrumb renders a shared <nav class="breadcrumb" aria-label="Breadcrumb"> trail.
export function breadcrumb(items: [label: string, href?: string][]): HTMLElement {
  const nav = el("nav", undefined, "breadcrumb");
  nav.setAttribute("aria-label", "Breadcrumb");
  items.forEach(([label, href], i) => {
    if (i > 0) {
      const sep = el("span", "/", "breadcrumb-sep");
      sep.setAttribute("aria-hidden", "true");
      nav.append(sep);
    }
    if (href) {
      nav.append(link(href, label));
    } else {
      const cur = el("span", label);
      cur.setAttribute("aria-current", "page");
      nav.append(cur);
    }
  });
  return nav;
}

// Sub-section tabs shared across Policies and Routines pages.
const POLICY_TABS: [href: string, label: string][] = [
  ["/policies", "Repositories"],
  ["/policies/evidence", "Evidence"],
  ["/policies/approval-memory", "Approval memory"],
];
const ROUTINE_TABS: [href: string, label: string][] = [
  ["/routines", "Active"],
  ["/routines/catalog", "Catalog"],
];
export type Section =
  | "/policies"
  | "/policies/evidence"
  | "/policies/approval-memory"
  | "/routines"
  | "/routines/catalog"
  | "/system";

function primarySectionOf(section: Section): NavSection {
  if (section === "/system") return "system";
  if (section.startsWith("/routines")) return "routines";
  return "policies";
}

// sectionNav builds the sub-tab row (.section-nav), the current tab marked aria-current="page":
// one state the screen reader and stylesheet read alike. System has no sub-tabs.
export function sectionNav(current: Section, get: typeof fetch = fetch): HTMLElement | null {
  if (current === "/system") return null;
  const isRoutinesSection = current.startsWith("/routines");
  const tabs = isRoutinesSection ? ROUTINE_TABS : POLICY_TABS;
  const nav = el("nav", undefined, "section-nav");
  nav.setAttribute("aria-label", isRoutinesSection ? "Routines" : "Policies");
  const links = new Map<string, HTMLAnchorElement>();
  for (const [href, label] of tabs) {
    const a = link(href, label);
    if (href === current) a.setAttribute("aria-current", "page");
    nav.append(a);
    links.set(href, a);
  }
  if (!isRoutinesSection) {
    void fetchInstall(get).then((info) => {
      const caps = info?.capabilities;
      if (!caps) return;
      const am = links.get("/policies/approval-memory");
      if (am && current !== "/policies/approval-memory" && caps.approvalMemory === false) {
        am.hidden = true;
      }
      if (caps.policies === false && current === "/policies/approval-memory") {
        const repos = links.get("/policies");
        const ev = links.get("/policies/evidence");
        if (repos) repos.hidden = true;
        if (ev) ev.hidden = true;
      }
    });
  }
  return nav;
}

// settingsFrame is a section page's chrome (Policies, Routines, System): the header (brand, title,
// primary nav, System gear icon, theme button), the section sub-tabs when applicable, then main.
export function settingsFrame(app: HTMLElement, title: string, section: Section, theme?: ThemeController, get: typeof fetch = fetch): HTMLElement {
  document.title = `${title} \u00b7 Maku`;
  ensureSkipLink("main");
  const primary = primarySectionOf(section);
  const header = el("header", undefined, "page-header");
  mountBrand(header);
  header.append(el("h1", title, "page-title"));
  const headerActions = el("div", undefined, "header-actions");
  mountPrimaryNav(headerActions, primary, get);
  mountSystemLink(headerActions, "/system", primary === "system");
  if (theme) mountThemeButton(headerActions, theme);
  header.append(headerActions);
  const main = el("main", undefined, "settings");
  main.id = "main";
  trackPinned({ header });
  const nav = sectionNav(section, get);
  if (!nav) {
    app.replaceChildren(header, main);
    return main;
  }
  app.replaceChildren(header, nav, main);
  // A phone's row scrolls sideways: the current tab starts in view, never past the edge.
  const cur = nav.querySelector<HTMLElement>('[aria-current="page"]');
  if (cur && cur.offsetLeft + cur.offsetWidth > nav.clientWidth) nav.scrollLeft = cur.offsetLeft + cur.offsetWidth - nav.clientWidth + 24; // clear of the fade
  return main;
}

function table(head: string[], rows: (string | Node)[][], cls = "", rowClass?: (index: number) => string | undefined): HTMLTableElement {
  const t = el("table", undefined, `rooms settings-table ${cls}`.trim());
  const tr = el("tr");
  for (const h of head) {
    const th = el("th", h);
    th.scope = "col";
    tr.append(th);
  }
  t.append(el("thead"), el("tbody"));
  t.tHead!.append(tr);
  for (const [ri, r] of rows.entries()) {
    const row = el("tr");
    const extra = rowClass?.(ri);
    if (extra) row.className = extra;
    for (const [i, c] of r.entries()) {
      const td = el("td");
      td.dataset.label = head[i] ?? ""; // a stacked phone table shows it
      td.append(c);
      row.append(td);
    }
    t.tBodies[0].append(row);
  }
  return t;
}

// Re-exported where the page's tests and neighbours import them from.
export { blockerActions, explain, LADDER_LEGEND, trackRecord, trackRecordParts } from "./settings-api";
export { READING } from "./class-card";

// evidenceAge is when the shown evidence was read, as a sentence, and why it is older when the
// newest read failed.
export function evidenceAge(r: Report, now: number = Date.now()): (string | Node)[] {
  if (!r.evidenceAt) return [r.evidenceError ? `${READING} (the last read failed: ${r.evidenceError.replaceAll("_", " ")})` : READING];
  return ["Evidence read ", timeText(r.evidenceAt, now), (r.evidenceError ? ` (the newest read failed: ${r.evidenceError.replaceAll("_", " ")})` : "") + "."];
}

// poll is how often, and how many times, a page with pending evidence asks again; a test shortens it.
export const poll = { every: 5000, times: 60 };

// failed puts why the page could not be read in its place, beside a Retry that reads it again.
function failed(main: HTMLElement, e: unknown, retry: () => void) {
  main.replaceChildren(e instanceof SignInRequired ? el("p", "signing in again…", "notice")
    : renderFetchError(explain(e instanceof Error ? e.message : String(e)), retry));
}

function loadingSkeleton(label: string, rows = 3): HTMLElement {
  const wrap = el("div", undefined, "skeleton");
  wrap.setAttribute("role", "status");
  wrap.setAttribute("aria-label", label);
  for (let i = 0; i < rows; i++) wrap.append(el("div", undefined, "sk-msg"));
  return wrap;
}

// mountSettings renders the Policies or System page at path (resolving legacy /settings* paths).
export async function mountSettings(app: HTMLElement, path: string, get: typeof fetch = fetch, theme?: ThemeController) {
  const redirected = canonicalPath(path);
  const target = redirected ?? path;
  if (redirected && typeof history !== "undefined" && typeof location !== "undefined" && location.pathname === path) {
    try {
      history.replaceState(history.state, "", `${redirected}${location.search}${location.hash}`);
    } catch { /* non-URL environment */ }
  }
  // PR15: a policy's page first, so /policies/policies/<name> is never read as a repository named so.
  const pol = target.match(/^\/policies\/policies\/([^/]+)$/);
  if (pol) return policyPage(app, decodeURIComponent(pol[1]), get, theme);
  const dec = target.match(/^\/policies\/([^/]+)\/([^/]+)\/decisions\/([0-9]+)$/);
  if (dec) return timelinePage(app, `${decodeURIComponent(dec[1])}/${decodeURIComponent(dec[2])}`, Number(dec[3]), get, theme);
  const repo = target.match(/^\/policies\/([^/]+)\/([^/]+)$/);
  if (repo) return repositoryPage(app, `${decodeURIComponent(repo[1])}/${decodeURIComponent(repo[2])}`, get, theme);
  if (target === "/policies") return repositories(app, get, theme);
  if (target === "/policies/evidence") return evidencePage(app, get, theme);
  return systemPage(app, get, theme);
}

// modeCounts is a report's classes by mode, the words the list and the home card show.
export function modeCounts(r: Report): Record<string, number> {
  const out: Record<string, number> = {};
  for (const c of r.classes) out[c.mode] = (out[c.mode] ?? 0) + 1;
  return out;
}

// readAll reads each repository's page, at most limit at a time; a failed read is its Error, in place.
// It never waits on the recent decisions, a GitHub search of seconds per repository: the pages
// that show them read them after drawing, with readRecent.
export async function readAll(repos: string[], get: typeof fetch, limit = 4): Promise<(RepositoryPage | Error)[]> {
  const out: (RepositoryPage | Error)[] = new Array(repos.length);
  await eachLimited(repos.length, limit, async (i) => {
    try { out[i] = await read<RepositoryPage>(`/api/policy/repositories/${repos[i]}`, get); }
    catch (e) { out[i] = e instanceof Error ? e : new Error(String(e)); }
  });
  return out;
}

// readRecent reads a repository's recent decisions into page; one the factory cannot answer marks
// the page recentUnavailable.
export async function readRecent(page: RepositoryPage, repository: string, get: typeof fetch): Promise<void> {
  try { page.recent = await read<Recent>(`/api/policy/repositories/${repository}/decisions`, get); }
  catch { page.recentUnavailable = true; }
}

// eachLimited runs fn for 0..n-1, at most limit at a time.
async function eachLimited(n: number, limit: number, fn: (i: number) => Promise<void>): Promise<void> {
  let next = 0;
  const worker = async () => { while (next < n) await fn(next++); };
  await Promise.all(Array.from({ length: Math.min(limit, n) }, worker));
}

const plural = (n: number, one: string, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;

function accountCard(href: string, title: string, purpose: string): HTMLAnchorElement {
  const a = link(href, "");
  a.className = "settings-card";
  const h3 = el("h3");
  const arrow = el("span", "\u2192", "settings-card-arrow");
  arrow.setAttribute("aria-hidden", "true");
  h3.append(el("span", title), arrow);
  a.append(h3, el("p", purpose));
  return a;
}

// accountsSection links the self-serve account pages (/link/github and /link/slack) from /system.
export function accountsSection(): HTMLElement {
  const sec = el("section", undefined, "settings-accounts");
  sec.setAttribute("aria-labelledby", "settings-accounts-heading");
  const h2 = el("h2", "Accounts");
  h2.id = "settings-accounts-heading";
  const cards = el("div", undefined, "settings-cards");
  cards.append(
    accountCard("/link/github", "GitHub account", "Link your GitHub account so Maku can verify repository permissions and attribute actions."),
    accountCard("/link/slack", "Slack account", "Link your Slack account to start tasks, receive updates, and approve runs from Slack."),
  );
  sec.append(h2, cards);
  return sec;
}

// evaluationWords is " · evaluation: observe · control 20 %" from the first page whose catalogue the
// factory answered: the team evaluation is the factory's, one for every repository. Empty when none did.
export function evaluationWords(pages: RepositoryPage[]): string {
  const e = pages.find((p) => p.catalogue)?.catalogue?.evaluation;
  return e ? ` · evaluation: ${e.mode} · control ${e.controlPercent} %` : "";
}

const INSTALL_NOTICE_LABELS: Record<string, string> = {
  unsafe_allow_runc: "unsandboxed runs (runc)",
  network_policy_none: "network policies off",
  shared_git_token: "shared Git write token",
  model_key_in_sandbox: "model key in sandbox",
  private_code_unacknowledged: "private code unacknowledged",
  db_single_replica: "single-replica database",
  chat_unsigned_deputy: "unsigned chat approvals",
  db_backups_off: "database backups off",
  substrate_s3_shared_snapshot_role: "Substrate S3 shared snapshot role",
};

function installNoticeLabel(code: string): string {
  return INSTALL_NOTICE_LABELS[code] ?? code.replaceAll("_", " ");
}

function authModeText(mode: string): string {
  if (mode === "oidc") return "OIDC";
  if (mode === "local") return "Local (no sign-in)";
  return mode;
}

// environmentSection renders the broker and factory versions and bounded environment facts from
// GET /api/install. Returns undefined for older brokers that omit version and environment.
export function environmentSection(info: InstallInfo): HTMLElement | undefined {
  const env = info.environment;
  const brokerVersion = env?.broker?.version || info.version;
  if (!brokerVersion && !env) return undefined;
  const factory = env?.factory;
  const mismatch = Boolean(brokerVersion && factory?.reachable && factory.version && factory.version !== brokerVersion);

  const sec = el("section", undefined, "settings-env");
  sec.setAttribute("aria-labelledby", "settings-env-heading");
  const head = el("div", undefined, "settings-env-head");
  const h2 = el("h2", "Environment");
  h2.id = "settings-env-heading";
  head.append(h2);
  if (mismatch) {
    const warn = el("span", "Version mismatch", "policy-condition");
    warn.dataset.tone = "warn";
    head.append(warn);
  }
  sec.append(head);

  const dl = el("dl", undefined, "settings-env-list");
  const add = (label: string, value: string | Node, cls?: string) => {
    dl.append(el("dt", label));
    const dd = el("dd", undefined, cls);
    dd.append(value);
    dl.append(dd);
  };

  if (brokerVersion) add("Broker version", el("code", brokerVersion, "settings-env-mono"));
  if (factory) {
    if (!factory.reachable) {
      add("Factory version", "Unreachable", "settings-env-warn");
    } else if (factory.version) {
      const wrap = el("span");
      wrap.append(el("code", factory.version, "settings-env-mono"));
      if (mismatch) wrap.append(" (differs from broker)");
      add("Factory version", wrap, mismatch ? "settings-env-warn" : undefined);
    } else {
      add("Factory version", "Not reported", "settings-env-muted");
    }
  }
  if (factory?.reachable && factory.name) {
    const wrap = el("span");
    wrap.append(el("code", factory.name, "settings-env-mono"));
    if (factory.demo) wrap.append(" · demo");
    add("Factory", wrap);
  }
  const bns = env?.broker?.namespace;
  const fns = factory?.reachable ? factory.namespace : undefined;
  if (bns && fns && bns !== fns) {
    add("Namespace", `broker: ${bns} · factory: ${fns}`);
  } else if (bns || fns) {
    add("Namespace", el("code", bns || fns!, "settings-env-mono"));
  }
  if (env?.broker?.authMode) add("Sign-in mode", authModeText(env.broker.authMode));
  if (factory?.reachable && factory.defaultHarness) add("Default harness", el("code", factory.defaultHarness, "settings-env-mono"));
  if (factory?.reachable && factory.policyStage) add("Merge policy stage", factory.policyStage);
  if (factory?.reachable && factory.hardening) add("Hardening", factory.hardening);
  if (factory?.reachable && typeof factory.routinesUIWrite === "boolean") {
    add("Routines UI write", factory.routinesUIWrite ? "Enabled (ConfigMap)" : "Disabled (YAML export only)");
  }
  if (Array.isArray(info.unsafe)) {
    if (info.unsafe.length === 0) add("Install notices", "None");
    else add("Install notices", `${plural(info.unsafe.length, "notice")}: ${info.unsafe.map(installNoticeLabel).join(", ")}`, "settings-env-warn");
  }

  sec.append(dl);
  return sec;
}

async function systemPage(app: HTMLElement, get: typeof fetch, theme?: ThemeController) {
  const main = settingsFrame(app, "System", "/system", theme, get);
  main.replaceChildren(loadingSkeleton("Loading system information", 2));
  const install = await fetchInstall(get);
  const nodes: HTMLElement[] = [];
  const envSec = install ? environmentSection(install) : undefined;
  if (envSec) nodes.push(envSec);
  else if (!install) nodes.push(renderFetchError("What is installed could not be read.", () => void systemPage(app, get, theme)));
  nodes.push(accountsSection());
  main.replaceChildren(...nodes);
}

function bindingHealth(r: Report): string | undefined {
  const refused = (r.bindings ?? []).filter((b) => !b.accepted);
  if (!refused.length) return undefined;
  return refused.map((b) => {
    const st = r.repositoryStatus?.status.classes?.find((x) => x.name === b.name);
    const detail = st?.message || b.reason || st?.reason || "no reason given";
    return `Refused binding ${b.name}: ${detail}. Fix the named field in the Repository or its binding, then check it again.`;
  }).join(" ");
}

function closestCell(r: Report): string | Node {
  const best = r.classes
    .filter((c) => c.mode === "shadow" && c.evidence)
    .sort((x, y) => Number(y.evidence!.eligible) - Number(x.evidence!.eligible) || y.evidence!.clean - x.evidence!.clean)[0];
  if (!best) return "-";
  const summary = `${best.class} ${cleanCount(best.evidence!, true)}`;
  if (!best.evidence!.eligible) return summary;
  const wrap = el("span", undefined, "closest-cell");
  wrap.append(summary, " ", statePill("Eligible", "ok"));
  return wrap;
}

// spanMessage puts one message in place of every cell after a row's name.
function spanMessage(row: HTMLTableRowElement, ...message: (string | Node)[]): void {
  const td = row.cells[1];
  td.colSpan = row.cells.length - 1;
  delete td.dataset.label; // no column's label describes it
  td.replaceChildren(...message);
  while (row.cells.length > 2) row.cells[2].remove();
}

async function repositories(app: HTMLElement, get: typeof fetch, theme?: ThemeController) {
  const main = settingsFrame(app, "Policies", "/policies", theme, get);
  main.replaceChildren(loadingSkeleton("Loading policies"));
  try {
    const [{ repositories }, policies] = await Promise.all([
      read<{ repositories: string[] }>("/api/policy/repositories", get),
      read<{ policies: PolicyReport[] }>("/api/policy/policies", get).then((x) => x.policies, () => undefined),
    ]);
    const tail = () => { if (policies?.length) main.append(el("h2", "Policy catalog"), policiesTable(policies)); };
    if (repositories.length === 0) {
      main.replaceChildren(el("p", "No repository you can read is configured."));
      tail();
      return;
    }
    const reading = (title = "The factory is reading this repository's decisions from GitHub.") => {
      const s = el("span", "\u2026", "reading");
      s.title = title;
      return s;
    };
    const repoCell = (repo: string, r?: Report) => {
      const name = el("div");
      name.append(link(`/policies/${repoPath(repo)}`, repo));
      if (!r) return name;
      const refused = (r.bindings ?? []).filter((b) => !b.accepted);
      const health = bindingHealth(r);
      if (health && refused.length) {
        const details = el("details", undefined, "repository-health");
        const summary = el("summary");
        summary.title = health;
        summary.append(statePill(plural(refused.length, "refused binding"), "warn"));
        details.append(summary, el("p", health));
        name.append(details);
      }
      return name;
    };
    // Paint the repository rows immediately once /api/policy/repositories returns, then fill each
    // row incrementally as its summary and decision counts arrive.
    const columns = ["Repository", "Merged on its own", "Merged after approval", "Would have merged", "Waited (7 days)", "Closest to going live"];
    const waiting = (repos: string[]) => table(columns,
      repos.map((repo) => [repoCell(repo), reading(), reading(), reading(), reading(), reading("Loading repository policy status.")]), "repo-table");
    const waitingRow = (repo: string) => waiting([repo]).tBodies[0].rows[0];
    const repoTable = waiting(repositories);
    const { box, apply } = filterField({ label: "Filter repositories", noun: ["repository", "repositories"],
      items: () => [...repoTable.tBodies[0].rows], text: (tr) => `${tr.cells[0].querySelector("a")?.textContent ?? tr.cells[0].textContent} ${tr.dataset.object ?? ""}` });
    const filterInput = box.querySelector<HTMLInputElement>('input[type="search"]');
    if (filterInput) {
      filterInput.name = "q";
      filterInput.placeholder = "Filter by owner/name\u2026";
      filterInput.spellcheck = false;
      filterInput.autocomplete = "off";
    }
    main.replaceChildren(box, repoTable);
    tail();
    const fill = async (i: number) => {
      const repo = repositories[i];
      const row = repoTable.tBodies[0].rows[i];
      const cells = row.cells;
      let report: Report;
      try {
        const summary = await read<{ report: Report; repository?: string }>(`/api/policy/repositories/${repo}?summary=1`, get);
        report = summary.report;
      } catch (e) {
        const msg = e instanceof Error ? e.message : String(e);
        // The name keeps its link: the repository's own page may read what this summary could not.
        spanMessage(row, renderFetchError(`Not readable: ${explain(msg)}`, () => {
          row.replaceWith(waitingRow(repo));
          void fill(i);
        }));
        return;
      }
      row.dataset.object = report.repositoryObject ?? "";
      cells[0].replaceChildren(repoCell(repo, report));
      cells[5].replaceChildren(closestCell(report));
      apply();
      const p: RepositoryPage = { report, promotions: [], exceptions: [], you: { login: "", maintainer: false, operator: false } };
      await readRecent(p, repo, get);
      const counts = p.recent ? decisionCounts(p.recent) : undefined;
      [counts?.automatic, counts?.afterApproval, counts?.wouldMerge, counts?.waited].forEach((n, j) => { cells[j + 1].replaceChildren(n === undefined ? "-" : String(n)); });
    };
    await eachLimited(repositories.length, 4, fill);
  } catch (e) { failed(main, e, () => void repositories(app, get, theme)); }
}

// loadingCell is what a cell of a row whose evidence the factory is still reading holds.
function loadingCell(): HTMLElement {
  const s = el("span", "reading GitHub\u2026", "reading");
  s.title = "The factory is reading this class's pull requests from GitHub; the row fills in on its own.";
  return s;
}

function modeBadge(mode: string): HTMLElement {
  const m = modeMeaning(mode);
  const b = el("span", m.label, "mode-badge");
  b.dataset.mode = mode;
  b.title = m.meaning;
  return b;
}

function refusedBinding(r: Report, cls: string): { detail: string } | undefined {
  const b = r.bindings?.find((x) => x.name === cls);
  const st = r.repositoryStatus?.status.classes?.find((x) => x.name === cls);
  if ((b && !b.accepted) || (st && !st.accepted)) {
    return { detail: st?.message || b?.reason || st?.reason || "binding refused" };
  }
  return undefined;
}

function pendingCount(r: Report): number {
  return r.classes.filter((c) => !c.evidence && !refusedBinding(r, c.class)).length;
}

type EvidenceFilter = "all" | "eligible" | "shadow" | "live";

async function evidencePage(app: HTMLElement, get: typeof fetch, theme?: ThemeController) {
  const main = settingsFrame(app, "Evidence", "/policies/evidence", theme, get);
  main.replaceChildren(loadingSkeleton("Loading evidence"));
  let repositories: string[];
  let pages: (RepositoryPage | Error)[];
  try {
    ({ repositories } = await read<{ repositories: string[] }>("/api/policy/repositories", get));
    pages = await readAll(repositories, get);
  } catch (e) { failed(main, e, () => void evidencePage(app, get, theme)); return; }

  let statusFilter: EvidenceFilter = "all";
  const filterBar = el("div", undefined, "filter evidence-filter");
  const search = el("input");
  search.type = "search";
  search.id = `filter-ev-${Math.random().toString(36).slice(2, 8)}`;
  search.name = "q";
  search.placeholder = "Filter by repository or class\u2026";
  search.spellcheck = false;
  search.autocomplete = "off";
  const searchLabel = el("label", "Filter evidence");
  searchLabel.htmlFor = search.id;
  const statusGroup = el("div", undefined, "evidence-status-filter");
  statusGroup.setAttribute("role", "group");
  statusGroup.setAttribute("aria-label", "Filter by status");
  const statusButtons: HTMLButtonElement[] = [];
  const statusChoices: [EvidenceFilter, string][] = [["all", "All"], ["eligible", "Eligible"], ["shadow", "Shadow"], ["live", "Live"]];
  for (const [value, label] of statusChoices) {
    const btn = el("button", label);
    btn.type = "button";
    btn.dataset.status = value;
    btn.setAttribute("aria-pressed", String(value === statusFilter));
    btn.onclick = () => {
      statusFilter = value;
      for (const b of statusButtons) b.setAttribute("aria-pressed", String(b.dataset.status === statusFilter));
      applyFilter();
    };
    statusButtons.push(btn);
    statusGroup.append(btn);
  }
  const filterCount = el("span", "", "filter-count");
  filterCount.setAttribute("aria-live", "polite");
  const filterEmpty = el("p", undefined, "filter-empty");
  filterEmpty.hidden = true;
  filterBar.append(searchLabel, search, statusGroup, filterCount, filterEmpty);

  const box = el("div", undefined, "evidence-list");
  main.replaceChildren(filterBar, box);

  const applyFilter = () => {
    const rows = [...box.querySelectorAll<HTMLTableRowElement>("table.evidence-table tbody tr")];
    filterBar.hidden = rows.length === 0;
    const words = search.value.toLowerCase().split(/\s+/).filter(Boolean);
    let shown = 0;
    for (const tr of rows) {
      const hay = (tr.dataset.search ?? "").toLowerCase();
      const matchText = words.every((w) => hay.includes(w));
      const matchStatus = statusFilter === "all"
        || (statusFilter === "eligible" && tr.dataset.eligible === "true")
        || (statusFilter === "shadow" && tr.dataset.mode === "shadow")
        || (statusFilter === "live" && tr.dataset.mode === "live");
      tr.hidden = !(matchText && matchStatus);
      if (!tr.hidden) shown++;
    }
    filterCount.textContent = `${shown} of ${plural(rows.length, "class", "classes")}`;
    filterEmpty.replaceChildren();
    filterEmpty.hidden = rows.length === 0 || shown > 0;
    if (rows.length > 0 && shown === 0) {
      const clear = el("button", "Clear");
      clear.type = "button";
      clear.onclick = () => {
        search.value = "";
        statusFilter = "all";
        for (const b of statusButtons) b.setAttribute("aria-pressed", String(b.dataset.status === "all"));
        applyFilter();
        search.focus();
      };
      filterEmpty.append("No class matches the current filter. ", clear);
    }
  };

  search.addEventListener("input", applyFilter);
  search.addEventListener("keydown", (e) => {
    if (e.key === "Escape" && search.value) { search.value = ""; applyFilter(); }
  });
  const onSlash = (e: KeyboardEvent) => {
    if (!search.isConnected) { document.removeEventListener("keydown", onSlash); return; }
    const t = e.target;
    if (e.key !== "/" || e.ctrlKey || e.metaKey || e.altKey) return;
    if (t instanceof HTMLElement && (["INPUT", "TEXTAREA", "SELECT"].includes(t.tagName) || t.isContentEditable)) return;
    e.preventDefault();
    search.focus();
  };
  document.addEventListener("keydown", onSlash);

  let exhausted = false;
  // cold is the repositories whose non-refused classes still lack evidence: a pod that had none
  // cached is reading it, so they are asked again until it lands, as the repository page does (#629).
  const cold = () => repositories.filter((_, i) => { const p = pages[i]; return !(p instanceof Error) && pending(p.report); });
  const totalPending = () => pages.reduce((sum, p) => sum + (p instanceof Error ? 0 : pendingCount(p.report)), 0);

  const draw = () => {
    const rows: (string | Node)[][] = [];
    const meta: { mode: string; eligible: boolean; search: string }[] = [];
    const errors: HTMLElement[] = [];
    for (const [i, r] of repositories.entries()) {
      const page = pages[i];
      if (page instanceof Error) {
        rows.push([link(`/policies/${repoPath(r)}`, r), "-", "-", "Not readable", renderFetchError(explain(page.message), () => {
          void readAll([r], get).then(([again]) => { pages[i] = again; draw(); });
        })]);
        meta.push({ mode: "error", eligible: false, search: r });
        continue;
      }
      if (page.report.evidenceError) errors.push(el("p", `${r}: the last evidence read failed: ${page.report.evidenceError.replaceAll("_", " ")}.`, "evidence-error"));
      for (const c of page.report.classes) {
        const e = c.evidence;
        const refused = refusedBinding(page.report, c.class);
        let track: string | Node;
        let blocks: string | Node;
        if (refused) {
          track = e ? trackRecord(e) : "-";
          blocks = statePill("Binding refused", "warn", refused.detail);
        } else if (!e) {
          track = loadingCell();
          blocks = loadingCell();
        } else if (c.mode === "live") {
          track = trackRecord(e);
          blocks = statePill("Already live", "muted");
        } else if (c.mode === "off" || c.mode === "disabled") {
          track = trackRecord(e);
          blocks = statePill("Off", "muted");
        } else if (e.eligible) {
          track = trackRecord(e);
          const promote = link(`/policies/${repoPath(r)}#class-${encodeURIComponent(c.class)}`, "Eligible to promote");
          promote.className = "state-pill";
          promote.dataset.tone = "ok";
          blocks = promote;
        } else {
          track = trackRecord(e);
          blocks = blockerActions(e).join(", ") || "no reason given";
        }
        rows.push([link(`/policies/${repoPath(r)}`, r), c.class, modeBadge(c.mode), track, blocks]);
        meta.push({ mode: c.mode, eligible: c.mode === "shadow" && !refused && !!e?.eligible, search: `${r} ${c.class} ${c.mode}` });
      }
    }
    const statusNodes: HTMLElement[] = [];
    const nPending = totalPending();
    if (nPending > 0) {
      const p = el("p", exhausted
        ? "Evidence is still updating \u2014 reload to check again."
        : `Reading evidence for ${plural(nPending, "class", "classes")}\u2026`, exhausted ? "evidence-age notice" : "evidence-age");
      p.setAttribute("role", "status");
      p.setAttribute("aria-live", "polite");
      statusNodes.push(p);
    }
    const legend = el("details", undefined, "ladder-legend");
    legend.append(el("summary", "How confidence is calculated"), el("p", LADDER_LEGEND));
    const evTable = table(["Repository", "Class", "Mode", "Track record", "Blocks promotion"], rows, "evidence-table");
    [...evTable.tBodies[0].rows].forEach((tr, idx) => {
      tr.dataset.mode = meta[idx].mode;
      tr.dataset.eligible = String(meta[idx].eligible);
      tr.dataset.search = meta[idx].search;
    });
    box.replaceChildren(...statusNodes, ...errors, legend, evTable);
    applyFilter();
  };
  draw();
  void (async () => {
    for (let n = 0; n < poll.times && cold().length; n++) {
      await new Promise((res) => setTimeout(res, poll.every));
      if (!app.contains(box)) return; // the page moved on
      const again = cold();
      const fresh = await readAll(again, get);
      if (!app.contains(box)) return;
      again.forEach((r, j) => { const p = fresh[j]; if (!(p instanceof Error)) pages[repositories.indexOf(r)] = p; });
      draw();
    }
    if (poll.times > 0 && cold().length && app.contains(box)) {
      exhausted = true;
      draw();
    }
  })();
}

async function repositoryPage(app: HTMLElement, repository: string, get: typeof fetch, theme?: ThemeController) {
  const main = settingsFrame(app, repository, "/policies", theme, get);
  const crumb = breadcrumb([["Policies", "/policies"], [repository]]);
  main.replaceChildren(crumb, loadingSkeleton("Loading repository policies"));
  let page: RepositoryPage;
  try {
    const [pages, policySpecs] = await Promise.all([
      readAll([repository], get),
      read<{ policies: PolicyReport[] }>("/api/policy/policies", get)
        .then((x) => Object.fromEntries(x.policies.map((p) => [p.name, p.spec])), () => ({})),
    ]);
    if (pages[0] instanceof Error) throw pages[0];
    page = pages[0];
    page.policySpecs = policySpecs;
  } catch (e) { failed(main, e, () => void repositoryPage(app, repository, get, theme)); main.prepend(crumb); return; }
  // The recent decisions, a GitHub search of seconds, fill their section once the page is drawn.
  const recent = readRecent(page, repository, get);
  const reload = () => void repositoryPage(app, repository, get, theme);
  const say = el("p", "", "notice");
  say.setAttribute("role", "status");
  say.setAttribute("aria-live", "polite");
  const r = page.report;
  const state = policyState(r);
  main.replaceChildren(crumb, policyHeader(r), modeLegend(), say);
  const file = fileLine(r);
  const headerShowsDrift = state === "central" && !file.prominent && file.text.includes("differs from")
    && conditionWords(servingStatus(r)).some((c) => c.word.startsWith("Not in sync") && c.tone === "warn");
  if (!headerShowsDrift) {
    const fl = el("p", file.text, "file-line");
    fl.dataset.prominent = String(file.prominent);
    main.append(fl);
  }
  const move = moveLine(r);
  if (move) main.append(el("p", move, "file-line"));

  if (r.hardening) {
    const h = el("p", hardeningLine(r.hardening), "hardening-readiness");
    h.dataset.hardened = String(r.hardening.hardened);
    main.append(h);
  }
  main.append(el("h2", "Policies"));
  const guardrails = el("details", undefined, "factory-guardrails");
  guardrails.append(el("summary", "Factory guardrails"));
  const guard = el("ul", undefined, "guardrails");
  for (const g of describeGuardrails(r.guardrails)) guard.append(el("li", g));
  guardrails.append(guard);
  main.append(guardrails);
  const classes = el("section", undefined, "policy-classes");
  main.append(classes);
  const age = (p: RepositoryPage) => { const e = el("p", undefined, "evidence-age"); e.append(...evidenceAge(p.report)); return e; };
  const draw = (p: RepositoryPage) => classes.replaceChildren(age(p),
    ...p.report.classes.map((c) => classCard(c, { page: p, get, say, reload, main })));
  draw(page);
  const filter = filterField({ label: "Filter policies", noun: ["policy", "policies"],
    items: () => [...classes.querySelectorAll<HTMLElement>("article.class-card")],
    text: (c) => ["h3", ".mode-badge"].map((q) => c.querySelector(q)?.textContent ?? "").join(" ") });
  const classFilterInput = filter.box.querySelector<HTMLInputElement>('input[type="search"]');
  if (classFilterInput) {
    classFilterInput.name = "q";
    classFilterInput.placeholder = "Filter by name or mode\u2026";
    classFilterInput.spellcheck = false;
    classFilterInput.autocomplete = "off";
  }
  classes.before(filter.box);
  void (async () => {
    let cur = page;
    for (let n = 0; n < poll.times && pending(cur.report); n++) {
      await new Promise((res) => setTimeout(res, poll.every));
      if (!app.contains(classes)) return;
      try {
        cur = await read<RepositoryPage>(`/api/policy/repositories/${repository}`, get);
        cur.policySpecs = page.policySpecs;
      } catch { continue; }
      if (app.contains(classes)) { draw(cur); filter.apply(); }
    }
  })();

  main.append(el("h2", "Recent decisions"));
  const decisions = el("p", "Reading recent decisions\u2026", "reading");
  main.append(decisions);
  const showDecisions = (): Element => (
    page.recent?.decisions.length ? recentDecisions(page.recent, undefined, livePolicies(page.report))
      : page.recentUnavailable ? renderFetchError("The recent decisions could not be read. The policies on this page still work.", () => {
        const wait = el("p", "Reading recent decisions\u2026", "reading");
        shown.replaceWith(wait);
        shown = wait;
        page.recentUnavailable = false;
        void readRecent(page, repository, get).then(putDecisions);
      })
        : el("p", "No decision was recorded in this window."));
  let shown: Element = decisions;
  const putDecisions = () => { const next = showDecisions(); shown.replaceWith(next); shown = next; };
  const filled = recent.then(putDecisions);

  main.append(el("h2", "Decision timeline"));
  const tl = el("form", undefined, "timeline-form");
  const pr = el("input");
  pr.type = "number";
  pr.name = "pr";
  pr.min = "1";
  pr.placeholder = "PR #";
  pr.setAttribute("aria-label", "pull request number");
  const go = el("button", "Open the timeline");
  go.type = "submit";
  tl.append(pr, go);
  tl.onsubmit = (ev) => {
    ev.preventDefault();
    if (Number(pr.value) > 0) location.assign(`/policies/${repoPath(r.repository)}/decisions/${Number(pr.value)}`);
  };
  main.append(tl);

  if (state === "repository") {
    main.append(el("h2", "Bindings"), el("p", `The bindings are in ${policyFile(r)}, which decides the policies: edit them there, by pull request.`, "editor-footer"));
  } else if (state !== "not-migrated") {
    main.append(el("h2", "Bindings editor"), bindingEditor(r, page.policySpecs ?? {}, page.you.maintainer, get));
  }
  await filled;
}

// policyHeader keeps health out of the way unless it needs an operator's action.
function policyHeader(r: Report): HTMLElement {
  if (policyState(r) === "not-migrated") {
    const box = el("p", "Not migrated yet: ", "not-migrated");
    box.append(el("code", "maku config migrate"), " prints its Repository.");
    return box;
  }
  const state = policyState(r);
  const st = servingStatus(r);
  const head = el("header", undefined, "policy-header");
  const dl = el("dl");
  const row = (k: string, v: string) => dl.append(el("dt", k), el("dd", v));
  row("Repository", r.repositoryObject!);
  if (st) row("Namespace", st.namespace);
  row("Authority", st?.status.authority ?? state);
  head.append(dl);
  const health = bindingHealth(r);
  if (health) head.append(el("p", health, "repository-health"));
  const problems = conditionWords(st).filter((c) => c.tone !== "ok" && !(health && c.word === "Bindings refused"));
  if (problems.length) {
    const chips = el("ul", undefined, "policy-conditions");
    for (const c of problems) {
      const li = el("li", c.word, "policy-condition");
      li.dataset.tone = c.tone;
      chips.append(li);
    }
    head.append(chips);
  }
  for (const c of problems) {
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
  if (state === "repository") head.append(el("p", `The repository's ${policyFile(r)} decides the policies; the Repository defers to it.`, "policy-authority"));
  const merge = mergeView(r);
  if (merge) head.append(merge);
  const read = el("p", "Policy read ", "policy-read");
  read.append(timeText(r.readAt), ".");
  head.append(read);
  return head;
}

// mergeView is a bound repository's merge settings as resolved (Q8), each key the Factory's
// mergeDefaults filled marked so; undefined without them.
function mergeView(r: Report): HTMLElement | undefined {
  const m = r.repositoryStatus?.status.merge;
  if (!m) return undefined;
  const from = new Set(r.repositoryStatus?.status.mergeDefaulted ?? []);
  const d = el("details", undefined, "repository-merge");
  d.append(el("summary", "Merge settings"));
  const ul = el("ul");
  for (const k of Object.keys(m).sort()) {
    const v = m[k];
    ul.append(el("li", `${k}: ${typeof v === "object" && v !== null ? JSON.stringify(v) : String(v)}${from.has(k) ? " (from the Factory)" : ""}`));
  }
  d.append(ul);
  return d;
}

// modeLegend says once what the three modes mean; a card's badge is only the word.
function modeLegend(): HTMLElement {
  const ul = el("ul", undefined, "mode-legend");
  for (const m of ["live", "shadow", "off"]) {
    const li = el("li");
    const b = el("span", modeMeaning(m).label, "mode-badge");
    b.dataset.mode = m;
    li.append(b, ` ${modeMeaning(m).meaning}`);
    ul.append(li);
  }
  return ul;
}

function pending(r: Report): boolean {
  return pendingCount(r) > 0;
}

const timelineTimeFmt = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" });

function formattedDateTime(iso: string): HTMLTimeElement {
  const t = el("time");
  t.dateTime = iso;
  const ms = Date.parse(iso);
  t.textContent = isNaN(ms) ? iso : timelineTimeFmt.format(new Date(ms));
  if (!isNaN(ms)) t.title = new Date(ms).toLocaleString();
  return t;
}

function verdictSummary(d: Decision): { label: string; tone: StateTone; reason: string } {
  let label: string;
  let tone: StateTone;
  if (["arm", "auto", "merge", "merged"].includes(d.verdict)) {
    label = "Merged automatically";
    tone = "ok";
  } else if (d.verdict === "shadow" && d.reason === "shadow_would_arm") {
    label = "Would merge (shadow)";
    tone = "info";
  } else if (d.verdict === "shadow") {
    label = "Shadow decision";
    tone = "muted";
  } else if (d.verdict === "human") {
    label = "Waited for a maintainer";
    tone = "warn";
  } else {
    label = d.verdict.replaceAll("_", " ");
    tone = "muted";
  }
  const reason = d.reason && d.reason !== "clean" && d.reason !== "armed"
    ? (REASONS[d.reason]?.long ?? d.reason.replaceAll("_", " "))
    : "";
  return { label, tone, reason };
}

function stepTone(status: string): "ok" | "bad" | "muted" {
  const s = status.toLowerCase();
  if (s === "pass" || s === "passed" || s === "ok") return "ok";
  if (s === "fail" || s === "failed" || s === "refused" || s === "blocked" || s === "error" || s === "denied") return "bad";
  return "muted";
}

// livePolicies names the policies the repository's report says are live now.
function livePolicies(r: Report): ReadonlySet<string> {
  return new Set(r.classes.filter((c) => c.mode === "live").map((c) => c.class));
}

async function timelinePage(app: HTMLElement, repository: string, pr: number, get: typeof fetch, theme?: ThemeController) {
  const main = settingsFrame(app, `${repository} #${pr}: decisions`, "/policies", theme, get);
  const crumb = breadcrumb([
    ["Policies", "/policies"],
    [repository, `/policies/${repoPath(repository)}`],
    [`PR #${pr}`],
  ]);
  main.replaceChildren(crumb, loadingSkeleton("Loading decision timeline", 2));
  try {
    const t = await read<Timeline>(`/api/policy/repositories/${repository}/decisions/${pr}`, get);
    main.replaceChildren(crumb);
    for (const url of t.unread ?? []) {
      const note = el("p", "Somebody edited a comment of the factory, and what the factory wrote cannot be read. A decision may be missing here: ");
      note.append(link(url, "the comment"));
      main.append(note);
    }
    if (t.decisions.length === 0 && !t.unread?.length) main.append(el("p", "The factory recorded no decision on this pull request."));
    const latest = t.decisions.reduce<Decision | undefined>((a, d) => (!a || Date.parse(d.at) >= Date.parse(a.at) ? d : a), undefined);
    for (const d of t.decisions) {
      const sec = el("section", undefined, "timeline");
      const h2 = el("h2", undefined, "timeline-heading");
      const v = verdictSummary(d);
      const headCode = el("code", `head ${d.head.slice(0, 7)}`);
      headCode.title = d.head;
      h2.append(
        statePill(v.label, v.tone),
        ` ${d.class}${v.reason ? ` \u2014 ${v.reason}` : ""} \u00b7 `,
        formattedDateTime(d.at),
        " \u00b7 ",
        headCode,
      );
      sec.append(h2);
      const links = el("p");
      links.append(link(d.commentURL, "the decision's PR comment"), " · ", link(d.policyURL, "the policy file's commits"));
      if (d === latest && d.verdict === "human") {
        // The timeline does not say which policies are live: the repository's report does. Unread, no link.
        void read<{ report: Report }>(`/api/policy/repositories/${repository}?summary=1`, get).then(({ report }) => {
          if (!ruleOffered({ policy: d.class, outcome: d.verdict }, true, livePolicies(report))) return;
          const ruleLink = link(approvalRuleHref(repository, d.class, pr), "Create approval rule");
          ruleLink.className = "decision-rule-link";
          links.append(" · ", ruleLink);
        }, () => {});
      }
      const stepsTable = table(
        ["Row", "Status", "Detail"],
        d.steps.map((s) => [s.row, statePill(s.status, stepTone(s.status)), s.detail ?? ""]),
        "",
        (idx) => stepTone(d.steps[idx].status) === "bad" ? "timeline-row-fail" : undefined,
      );
      const revTable = table(
        ["Input", "Status", "Revision"],
        d.revisions.map((s) => [s.row, statePill(s.status, stepTone(s.status)), s.detail ?? ""]),
        "",
        (idx) => stepTone(d.revisions[idx].status) === "bad" ? "timeline-row-fail" : undefined,
      );
      sec.append(links, stepsTable, el("h3", "Bound to"), revTable);
      main.append(sec);
    }
  } catch (e) { failed(main, e, () => void timelinePage(app, repository, pr, get, theme)); main.prepend(crumb); }
}
