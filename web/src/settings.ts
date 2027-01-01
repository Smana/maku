// SPDX-License-Identifier: Apache-2.0

// The settings pages (merge policy stage 6, policyManagement.promotion): each repository's merge
// classes with their promotion evidence, the promotion request and its records, and operator
// exceptions. The broker decides every write (MP17): this page shows what it answers, and a
// button it hides is only a convenience. Every value is written as text.

import { failed as saveFailed, fetchAdvice, setSwitches } from "./advice-api";
import { renderAdviceSwitches } from "./bell";
import { renderFetchError } from "./controls";
import { api, SignInRequired } from "./api";
import { READING } from "./class-card";
import type { Sentence } from "./sentence";
import { explain, read, timeText } from "./settings-api";
import { mountIndex } from "./policies-index";
import { repositoryPage } from "./repository-page";
import { policyPage } from "./policy-page";
import { livePolicies, refusedBinding } from "./policy-progress";
import type { PolicyFile } from "./policy-editor";
import { absoluteTime, plural } from "./format";
import { personNodes } from "./person";
import { ruleOffered, type Recent } from "./decisions";
import { reasonText } from "./reasons";
import { INTROS, type Intro } from "./intros";
import { type Crumb, mountShell } from "./shell";
import { loadingSkeleton } from "./states";
import { type StateTone, statePill, toneOf } from "./badges";
import { fetchInstall, type InstallBrokerEnv, type InstallFactoryEnv, type InstallInfo } from "./install-banner";
import type { NavSection } from "./settingslink";
import { canonicalRepository } from "./repository";
import { approvalRuleHref, repoPath } from "./summary";
import type { ThemeController } from "./theme";
import type { WorkflowStage } from "./workflow-words";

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
    config?: { checks?: "declared" | "absent" | "invalid"; lastValid?: { path: string; blobSHA?: string; commit?: string; readAt?: string }[] };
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

export interface Step2 { row: string; status: string; detail?: string }
export interface Decision {
  at: string; head: string; class: string; verdict: string; reason: string; steps: Step2[]; revisions: Step2[];
  commentURL: string; policyURL: string; resolved?: string; approvalFiles?: string[];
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
  ceilingUSD?: number; stepUp?: string; stepUpCeilingUSD?: number; stepUpAsks?: boolean; path?: string[];
  escalation?: { outOfBudget?: string; notConverged?: string } | null;
  stages?: WorkflowStage[]; // absent from a factory that predates them, and where triage chooses the stages
}
export interface Catalogue {
  repository: string; evaluation: { mode: string; controlPercent: number }; approveToMerge: boolean; maintainer: boolean;
  classes: CatalogueClass[]; defaultWorkflow: string; profiles: Record<string, CatalogueProfile>;
  // The repository's own file that chose defaultWorkflow, or "platform"; unset from a factory that reads no choice there.
  defaultFrom?: string;
}
export interface RepositoryPage {
  report: Report; promotions: Promotion[]; exceptions: Exception[];
  you: { login: string; maintainer: boolean; operator: boolean };
  catalogue?: Catalogue | null;
  policySpecs?: Record<string, Record<string, unknown>>;
  recent?: Recent;
  recentUnavailable?: boolean;
}

// learningHref is where an address of the old Learning page leads: the Skills tab of the repository it
// names, with its skill, else the repositories.
export function learningHref(search: string): string {
  const q = new URLSearchParams(search);
  const repo = canonicalRepository(q.get("repo"));
  if (!/^[^/]+\/[^/]+$/.test(repo)) return "/policies";
  const to = new URLSearchParams({ tab: "skills" });
  if (q.get("skill")) to.set("skill", q.get("skill")!);
  return `/policies/${repoPath(repo)}?${to}`;
}

// canonicalPath maps old addresses (/settings*, the Evidence page) to the page that took their place, or null.
export function canonicalPath(path: string): string | null {
  if (path === "/settings") return "/system";
  if (path === "/settings/merge-policies") return "/policies";
  if (path.startsWith("/settings/merge-policies/")) return `/policies/${path.slice("/settings/merge-policies/".length)}`;
  if (path === "/settings/evidence" || path === "/policies/evidence") return "/policies"; // the index holds the evidence
  if (path === "/settings/approval-memory") return "/policies/approval-memory";
  return null;
}

// The routes this module answers, as the broker serves them (canonical + legacy aliases).
export function isSettings(path: string): boolean {
  const target = canonicalPath(path) ?? path;
  return target === "/system"
    || /^\/policies(\/[^/]+\/[^/]+(\/decisions\/[0-9]+)?)?$/.test(target);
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

// Sub-section tabs shared across Policies and Routines pages.
const POLICY_TABS: [href: string, label: string][] = [
  ["/policies", "Repositories"],
  ["/policies/approval-memory", "Approval memory"],
];
const ROUTINE_TABS: [href: string, label: string][] = [
  ["/routines", "Active"],
  ["/routines/catalog", "Catalog"],
];
export type Section =
  | "/policies"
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
  nav.setAttribute("aria-label", isRoutinesSection ? "Routines" : "Repositories");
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
      if (caps.policies === false && !caps.skills && !caps.recommendations && current === "/policies/approval-memory") {
        const repos = links.get("/policies");
        if (repos) repos.hidden = true;
      }
    });
  }
  return nav;
}

// The sentence of each section's first page; a page below it names its own.
const SECTION_INTROS: Record<Section, Intro> = {
  "/policies": INTROS.policies,
  "/policies/approval-memory": INTROS.approvalMemory,
  "/routines": INTROS.routines,
  "/routines/catalog": INTROS.catalog,
  "/system": INTROS.system,
};

// settingsFrame is a section page's shell (Policies, Routines, System) with the section's tabs. crumbs
// lead to a page below the section's first; it returns the empty main.
export function settingsFrame(app: HTMLElement, title: string, section: Section, theme?: ThemeController, get: typeof fetch = fetch,
  opts: { crumbs?: Crumb[]; intro?: Intro } = {}): HTMLElement {
  const nav = sectionNav(section, get);
  const { main } = mountShell(app, { section: primarySectionOf(section), title, theme, get, crumbs: opts.crumbs, intro: opts.intro ?? SECTION_INTROS[section], tabs: nav ?? undefined });
  main.className = "settings";
  // A phone's row scrolls sideways: the current tab starts in view, never past the edge.
  const cur = nav?.querySelector<HTMLElement>('[aria-current="page"]');
  if (nav && cur && typeof requestAnimationFrame === "function") {
    requestAnimationFrame(() => {
      if (!nav.isConnected) return;
      const right = cur.offsetLeft + cur.offsetWidth;
      if (right > nav.clientWidth) nav.scrollLeft = right - nav.clientWidth + 24; // clear of the fade
    });
  }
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
  if (!r.evidenceAt) return [r.evidenceError ? `${READING} (the last read failed: ${evidenceErrorText(r.evidenceError)})` : READING];
  return ["Evidence read ", timeText(r.evidenceAt, now), (r.evidenceError ? ` (the newest read failed: ${evidenceErrorText(r.evidenceError)})` : "") + "."];
}

// poll is how often, and how many times, a page with pending evidence asks again; a test shortens it.
export const poll = { every: 5000, times: 60 };

// failed puts why the page could not be read in its place, beside a Retry that reads it again.
export function failed(main: HTMLElement, e: unknown, retry: () => void) {
  if (e instanceof SignInRequired) {
    const p = el("p", "Signed out.", "notice");
    p.setAttribute("role", "alert");
    main.replaceChildren(p);
    return;
  }
  main.replaceChildren(renderFetchError(explain(e instanceof Error ? e.message : String(e)), retry));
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
  if (target === "/policies") return mountIndex(app, get, theme);
  return systemPage(app, get, theme);
}

// readRecent reads a repository's recent decisions, undefined when the factory cannot answer.
export function readRecent(repository: string, get: typeof fetch): Promise<Recent | undefined> {
  return read<Recent>(`/api/policy/repositories/${repository}/decisions`, get).catch(() => undefined);
}

function pageCard(href: string, title: string, purpose: string): HTMLAnchorElement {
  const a = link(href, "");
  a.className = "settings-card";
  const h3 = el("h3");
  const arrow = el("span", "\u2192", "settings-card-arrow");
  arrow.setAttribute("aria-hidden", "true");
  h3.append(el("span", title), arrow);
  a.append(h3, el("p", purpose));
  return a;
}

// Me is GET /api/me: the reader's own account and GitHub link.
interface Me { principal: string; github: { state: string; login?: string; linkedAt?: string } }

// signedIn is the sentence for who is reading; an older broker, which has no such route, gets none.
async function signedIn(get: typeof fetch): Promise<HTMLElement | undefined> {
  const p = el("p", undefined, "signed-in");
  try {
    const r = await api("/api/me", {}, get);
    if (r.status === 404) return undefined;
    if (!r.ok) throw new Error(String(r.status));
    const me = (await r.json()) as Me;
    p.append("You are signed in as ", ...personNodes(me.principal, { login: me.github.login }), ".");
    const { state, linkedAt } = me.github;
    if (state === "linked") p.append(` Your GitHub account has been linked${linkedAt ? ` since ${absoluteTime(linkedAt)}` : ""}.`);
    if (state === "none") p.append(" Your GitHub account is not linked: Maku cannot tell what you may see or approve.");
    if (state === "unknown") p.append(" Maku could not check your GitHub link just now.");
  } catch (e) {
    if (e instanceof SignInRequired) return undefined;
    p.textContent = "Maku could not check who you are signed in as.";
  }
  return p;
}

// accountsSection says who is signed in and links the self-serve account pages (/link/github and
// /link/slack) from /system.
export function accountsSection(who?: HTMLElement): HTMLElement {
  const sec = el("section", undefined, "settings-accounts");
  sec.setAttribute("aria-labelledby", "settings-accounts-heading");
  const h2 = el("h2", "Accounts");
  h2.id = "settings-accounts-heading";
  const cards = el("div", undefined, "settings-cards");
  cards.append(
    pageCard("/link/github", "GitHub account", "Link your GitHub account so Maku can verify repository permissions and attribute actions."),
    pageCard("/link/slack", "Slack account", "Link your Slack account to start tasks, receive updates, and approve runs from Slack."),
  );
  sec.append(h2, ...(who ? [who] : []), cards);
  return sec;
}

// workflowsSection leads to the Workflows page, which has no link in the header (WP6).
function workflowsSection(): HTMLElement {
  const sec = el("section"), cards = el("div", undefined, "settings-cards");
  cards.append(pageCard("/workflows", "Every workflow, stage by stage", "See what each one runs, which settings are yours, and where a failed task goes next."));
  sec.append(el("h2", "Workflows"), cards);
  return sec;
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

// Why GitHub's evidence could not be read, as internal/factory/evidence names it.
const EVIDENCE_ERRORS: Record<string, string> = {
  rate_limited: "GitHub refused more reads for now",
  deadline_exceeded: "GitHub took too long to answer",
  cancelled: "the read was stopped",
  unreadable: "GitHub's answer could not be read",
};
export const evidenceErrorText = (code: string): string => EVIDENCE_ERRORS[code] ?? reasonText(code);

function installNoticeLabel(code: string): string {
  return INSTALL_NOTICE_LABELS[code] ?? reasonText(code);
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
  const [install, who] = await Promise.all([fetchInstall(get), signedIn(get)]);
  const nodes: HTMLElement[] = [];
  const envSec = install ? environmentSection(install) : undefined;
  if (envSec) nodes.push(envSec);
  else if (!install) nodes.push(renderFetchError("What is installed could not be read.", () => void systemPage(app, get, theme)));
  if (install?.capabilities?.workflows) nodes.push(workflowsSection());
  nodes.push(accountsSection(who));
  if (install?.capabilities?.recommendations) {
    try {
      let advice = await fetchAdvice(get);
      const sec = document.createElement("section");
      sec.className = "settings-section settings-recommendations";
      const h2 = document.createElement("h2");
      h2.textContent = "Recommendations";
      const notice = el("p", undefined, "notice settings-switches-error");
      notice.setAttribute("role", "alert");
      notice.hidden = true;
      const render = () => {
        const activeName = document.activeElement instanceof HTMLInputElement && sec.contains(document.activeElement)
          ? document.activeElement.name : "";
        const flip = (v: { ask: boolean; start: boolean }) => {
          const before = advice;
          advice = { ...advice, ...v };
          notice.textContent = "";
          notice.hidden = true;
          void setSwitches(v, get).catch(() => {
            advice = before;
            notice.textContent = saveFailed;
            notice.hidden = false;
            render();
          });
        };
        sec.replaceChildren(h2, renderAdviceSwitches(advice, flip, "settings-switches"), notice);
        if (activeName) sec.querySelector<HTMLInputElement>(`input[name="${activeName}"]`)?.focus();
      };
      render();
      nodes.push(sec);
    } catch { /* bonus setting: omit if unavailable */ }
  }
  main.replaceChildren(...nodes);
}

// bindingHealth says which bindings are refused, each with its field and what to do.
export function bindingHealth(r: Report): string | undefined {
  const refused = (r.bindings ?? []).filter((b) => !b.accepted);
  if (!refused.length) return undefined;
  return refused.map((b) => {
    const st = r.repositoryStatus?.status.classes?.find((x) => x.name === b.name);
    const detail = st?.message || b.reason || st?.reason || "no reason given";
    return `Refused binding ${b.name}: ${detail}. Fix the named field in the Repository or its binding, then check it again.`;
  }).join(" ");
}

// pending is whether the factory is still reading a policy's evidence.
export function pending(r: Report): boolean {
  return r.classes.some((c) => !c.evidence && !refusedBinding(r, c.class));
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
    ? reasonText(d.reason)
    : "";
  return { label, tone, reason };
}

async function timelinePage(app: HTMLElement, repository: string, pr: number, get: typeof fetch, theme?: ThemeController) {
  const main = settingsFrame(app, `${repository} #${pr}: decisions`, "/policies", theme, get, { intro: INTROS.decisions,
    crumbs: [{ label: "Repositories", href: "/policies" }, { label: repository, href: `/policies/${repoPath(repository)}` }, { label: `PR #${pr}` }] });
  main.replaceChildren(loadingSkeleton("Loading decision timeline", 2));
  try {
    const t = await read<Timeline>(`/api/policy/repositories/${repository}/decisions/${pr}`, get);
    main.replaceChildren();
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
        timeText(d.at),
        " \u00b7 ",
        headCode,
      );
      sec.append(h2);
      const links = el("p");
      links.append(link(d.commentURL, "the decision's PR comment"), " · ", link(d.policyURL, "the policy file's commits"));
      if (d === latest && d.verdict === "human") {
        // The timeline does not say which policies are live: the repository's report does. Unread, no link.
        void read<{ report: Report }>(`/api/policy/repositories/${repository}?summary=1`, get).then(({ report }) => {
          if (!ruleOffered({ policy: d.class, outcome: d.verdict, reason: d.reason }, true, livePolicies(report))) return;
          const ruleLink = link(approvalRuleHref(repository, d.class, pr), "Create approval rule");
          ruleLink.className = "decision-rule-link";
          links.append(" · ", ruleLink);
        }, () => {});
      }
      const stepsTable = table(
        ["Row", "Status", "Detail"],
        d.steps.map((s) => [s.row, statePill(s.status, toneOf(s.status)), s.detail ?? ""]),
        "",
        (idx) => toneOf(d.steps[idx].status) === "bad" ? "timeline-row-fail" : undefined,
      );
      const revTable = table(
        ["Input", "Status", "Revision"],
        d.revisions.map((s) => [s.row, statePill(s.status, toneOf(s.status)), s.detail ?? ""]),
        "",
        (idx) => toneOf(d.revisions[idx].status) === "bad" ? "timeline-row-fail" : undefined,
      );
      sec.append(links, stepsTable, el("h3", "Bound to"), revTable);
      main.append(sec);
    }
  } catch (e) { failed(main, e, () => void timelinePage(app, repository, pr, get, theme)); }
}
