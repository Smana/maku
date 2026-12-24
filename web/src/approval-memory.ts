// SPDX-License-Identifier: Apache-2.0

// Approval memory's page (merge policy stage 5), /policies/approval-memory: the saved grants the
// viewer may read, searched by text and status, each with its exact predicate, its expiry and its
// last use, revoked, renewed or reconfirmed in place, and the whole list exportable as YAML. The
// broker decides who may do what (MP17): a refused action comes back as its bounded code, shown
// as is. Every string is a maintainer's or the broker's, so all of it enters the DOM as text.

import { readQuery, syncQuery } from "./query";
import { explain, read } from "./settings-api";
import type { Timeline } from "./settings";
import { loadingSkeleton } from "./states";
import { gatherStarts, startsView, type Starts } from "./rule-starts";
import { statePill } from "./badges";
import { api } from "./api";
import { button, el, renderFetchError } from "./controls";
import { outLink } from "./links";
import { repoPath } from "./summary";
import { timeText } from "./format";
import { personOf } from "./person";

// Grant is one grant as GET /api/approval-memory/grants lists it.
export interface Grant {
  id: string;
  version: number;
  repository: string;
  class: string;
  files: string[];
  diffShape?: string;
  policyHash: string;
  originPR: number;
  createdBy: string;
  expiresAt: string;
  status: string;
  lastUsedAt?: string;
  lastUsedPR?: number;
}

export interface GrantList {
  grants: Grant[];
  unverified?: boolean;
}

// The statuses the filter offers, as the broker names them.
export const statuses = ["active", "suspended", "expired", "revoked", "disabled"];

// The actions a grant's status offers. Revoked and disabled are for good.
export function actionsFor(status: string): string[] {
  switch (status) {
    case "active":
      return ["renew", "revoke"];
    case "suspended":
      return ["reconfirm", "revoke"];
    case "expired":
      return ["renew", "revoke"];
  }
  return [];
}

const grantErrorMessages: Record<string, string> = {
  repository_permission: "Only a maintainer with write access to this repository may do this.",
  grant_state: "This rule has changed or its current status does not allow that action. Reload and try again.",
  not_found: "Rule not found, or not readable with your GitHub access.",
  no_grant: "Rule not found, or not readable with your GitHub access.",
  bad_predicate: "Check the rule fields: repository, policy, pull request, policy hash, caught files, and lifetime (1\u2013365 days) must be valid.",
  bad_json: "The request could not be read. Check the form fields and try again.",
  bad_status: "Unknown status filter.",
  access_unverified: "GitHub could not verify your repository access right now. Retry.",
  grants_unavailable: "Approval rules are unavailable right now. Retry.",
  web_only: "This action is only allowed from a signed-in web session.",
  cross_origin: "Request origin did not match this server.",
  no_action: "That action is not supported.",
};

// explainGrantError maps bounded broker refusal codes to plain English.
export function explainGrantError(code: string): string {
  return grantErrorMessages[code] ?? explain(code);
}

const codeRE = /^[a-z][a-z_]{0,47}$/;

// fetchGrants lists the grants the viewer may read, narrowed by q (a search) and status.
export async function fetchGrants(q: string, status: string, get: typeof fetch = fetch): Promise<GrantList> {
  const p = new URLSearchParams();
  if (q) p.set("q", q);
  if (status) p.set("status", status);
  const qs = p.toString();
  const r = await api(`/api/approval-memory/grants${qs ? `?${qs}` : ""}`, {}, get);
  if (!r.ok) throw new Error(`The rules are unavailable: ${r.status}.`);
  const body = (await r.json()) as GrantList;
  return { grants: Array.isArray(body.grants) ? body.grants : [], unverified: body.unverified === true };
}

// moveGrant posts one action on a grant; a refusal's bounded code ("repository_permission",
// "grant_state", …) is the error's message.
export async function moveGrant(id: string, action: string, body: Record<string, unknown>, get: typeof fetch = fetch): Promise<Grant> {
  const r = await api(`/api/approval-memory/grants/${encodeURIComponent(id)}/${encodeURIComponent(action)}`,
    { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) }, get);
  if (r.ok) return (await r.json()) as Grant;
  let code = `HTTP ${r.status}`;
  try {
    const b = (await r.json()) as { error?: unknown };
    if (typeof b.error === "string" && codeRE.test(b.error)) code = b.error;
  } catch { /* not JSON: the status says it */ }
  throw new Error(code);
}

// predicate is a grant's exact predicate in one line: what it matches, never more.
export function predicate(g: Grant): string {
  const shape = g.diffShape ? `, diff shape ${g.diffShape}` : "";
  return `${g.repository} · ${g.class} · every caught file matches ${g.files.join(" | ")}${shape} · policy ${g.policyHash}`;
}

// GrantEvent is one entry of a grant's audit, as GET /api/approval-memory/grants/{id} answers it.
export interface GrantEvent {
  event: string;
  version: number;
  actor: string;
  reason?: string;
  pr?: number;
  head?: string;
  at: string;
}

export interface GrantDetail {
  grant: Grant;
  events: GrantEvent[];
  outside: string[];
}

// Proposal is a rule before (preview) and after (create) it is saved.
export interface Proposal {
  grant?: Grant;
  predicate: { repository: string; class: string; files: string[]; diffShape?: string; policyHash: string };
  matches: string;
  outside: string[];
  expiresAt: string;
  revoke: string;
  mergeOnce: string;
}

// RuleRequest is what the page posts for a preview or a create.
export interface RuleRequest {
  repository: string;
  class: string;
  caughtFiles: string[];
  diffShape?: string;
  policyHash: string;
  pullRequest: number;
  lifetimeDays?: number;
}

// The events that are the grant's use, and those that are its outcome.
export const usageEvents = ["used"];
export const outcomeEvents = ["suspended", "reconfirmed", "renewed", "expired", "revoked", "disabled"];

// fetchGrant reads one grant with its audit.
export async function fetchGrant(id: string, get: typeof fetch = fetch): Promise<GrantDetail> {
  const r = await api(`/api/approval-memory/grants/${encodeURIComponent(id)}`, {}, get);
  if (!r.ok) throw new Error(`The rule's history is unavailable: ${r.status}.`);
  const d = (await r.json()) as GrantDetail;
  return { grant: d.grant, events: Array.isArray(d.events) ? d.events : [], outside: Array.isArray(d.outside) ? d.outside : [] };
}

async function postRule(path: string, req: RuleRequest, get: typeof fetch): Promise<Proposal> {
  const r = await api(path, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(req) }, get);
  if (r.ok) return (await r.json()) as Proposal;
  let code = `HTTP ${r.status}`;
  try {
    const b = (await r.json()) as { error?: unknown };
    if (typeof b.error === "string" && codeRE.test(b.error)) code = b.error;
  } catch { /* not JSON: the status says it */ }
  throw new Error(code);
}

// previewRule asks the broker what a rule would be, saving nothing; createRule saves it.
export const previewRule = (req: RuleRequest, get: typeof fetch = fetch) => postRule("/api/approval-memory/preview", req, get);
export const createRule = (req: RuleRequest, get: typeof fetch = fetch) => postRule("/api/approval-memory/grants", req, get);

// ruleFromQuery reads a rule request from the page's query, so a pull request's decision can link
// to the rule form prefilled: ?repository=&class=&pr=&resolved=&file=…&file=…. resolved= is
// the decision record's class definition hash (B13); policy=, its name before, is read for one release.
export function ruleFromQuery(search: string): Partial<RuleRequest> {
  const q = new URLSearchParams(search);
  const pr = Number(q.get("pr"));
  return { repository: q.get("repository") ?? "", class: q.get("class") ?? "", policyHash: q.get("resolved") ?? q.get("policy") ?? "",
    pullRequest: Number.isInteger(pr) && pr > 0 ? pr : 0, caughtFiles: q.getAll("file") };
}

function eventLine(e: GrantEvent): HTMLLIElement {
  const on = e.pr ? ` on #${e.pr}` : "";
  const head = e.head ? ` at ${e.head.slice(0, 7)}` : "";
  const why = e.reason ? `: ${e.reason}` : "";
  const li = el("li");
  li.append(timeText(e.at), ` ${e.event} (v${e.version}) by ${e.actor}${on}${head}${why}`);
  return li;
}

// history renders a grant's usage (its merges) and outcome (every change of its status).
export function history(d: GrantDetail): HTMLElement {
  const box = el("div", { className: "grant-history" });
  const used = d.events.filter((e) => usageEvents.includes(e.event));
  const outcome = d.events.filter((e) => outcomeEvents.includes(e.event));
  const section = (title: string, evs: GrantEvent[], none: string) => {
    const ul = el("ul");
    ul.append(...(evs.length ? evs.map(eventLine) : [el("li", { textContent: none })]));
    return [el("h3", { textContent: title }), ul];
  };
  box.append(...section("Usage history", used, "Never used."), ...section("Outcome history", outcome, "No change since it was created."));
  return box;
}

type StatusTone = "ok" | "warn" | "muted" | "bad";

function statusTone(status: string): StatusTone {
  switch (status) {
    case "active": return "ok";
    case "suspended": return "warn";
    case "revoked": return "bad";
    default: return "muted";
  }
}

function statusLabel(status: string): string {
  return status ? status[0].toUpperCase() + status.slice(1) : status;
}

const ACTION_LABELS: Record<string, { idle: string; busy: string }> = {
  renew: { idle: "Renew", busy: "Renewing\u2026" },
  reconfirm: { idle: "Reconfirm", busy: "Reconfirming\u2026" },
  revoke: { idle: "Revoke", busy: "Revoking\u2026" },
};

const REVOKE_CONFIRM_MS = 10_000;

function row(g: Grant, act: (g: Grant, action: string) => Promise<void>, get: typeof fetch): HTMLLIElement {
  const li = el("li", { className: "grant" });
  li.dataset.id = g.id;
  li.dataset.status = g.status;
  const head = el("div", { className: "grant-head" });
  const title = el("strong", { className: "grant-title", textContent: `${g.repository} \u00b7 ${g.class}` });
  const pill = statePill(statusLabel(g.status), statusTone(g.status));
  const idCode = el("code", { className: "grant-id", textContent: g.id.slice(0, 8), title: `${g.id} version ${g.version}` });
  head.append(title, " ", pill, " ", idCode);

  const facts = el("div", { className: "grant-facts" });
  facts.append(`from #${g.originPR} by ${personOf(g.createdBy)} \u00b7 expires `, timeText(g.expiresAt), " \u00b7 last used ", g.lastUsedAt ? timeText(g.lastUsedAt) : "never");
  if (g.lastUsedPR) facts.append(` on #${g.lastUsedPR}`);

  const actions = el("div", { className: "grant-actions" });
  const allowed = actionsFor(g.status);
  // Positive action first (Renew / Reconfirm), History in the middle, destructive Revoke last.
  for (const a of allowed.filter((x) => x !== "revoke")) {
    const labels = ACTION_LABELS[a] ?? { idle: statusLabel(a), busy: `${statusLabel(a)}\u2026` };
    const b = button(labels.idle, a, async () => {
      b.disabled = true;
      b.textContent = labels.busy;
      try { await act(g, a); }
      finally {
        b.disabled = false;
        b.textContent = labels.idle;
      }
    });
    actions.append(b);
  }

  const slot = el("div");
  const historyBtn = button("History", "history", async () => {
    if (slot.firstChild && !slot.querySelector(".fetch-error")) {
      slot.replaceChildren();
      historyBtn.setAttribute("aria-expanded", "false");
      return;
    }
    historyBtn.disabled = true;
    try {
      slot.replaceChildren(history(await fetchGrant(g.id, get)));
      historyBtn.setAttribute("aria-expanded", "true");
    } catch (e) {
      slot.replaceChildren(renderFetchError(explainGrantError((e as Error).message), () => historyBtn.click()));
      historyBtn.setAttribute("aria-expanded", "false");
    } finally {
      historyBtn.disabled = false;
    }
  });
  historyBtn.setAttribute("aria-expanded", "false");
  actions.append(historyBtn);

  if (allowed.includes("revoke")) {
    const confirmWrap = el("span", { className: "confirm" });
    confirmWrap.setAttribute("aria-live", "polite");
    let timer: ReturnType<typeof setTimeout> | undefined;
    const cancel = button("Cancel", "revoke-cancel", () => { reset(); });
    const reset = () => {
      const focused = document.activeElement === cancel;
      clearTimeout(timer);
      timer = undefined;
      revokeBtn.textContent = "Revoke";
      cancel.remove();
      if (focused) revokeBtn.focus();
    };
    const revokeBtn = button("Revoke", "revoke", async () => {
      if (timer === undefined) {
        revokeBtn.textContent = "Confirm revoke";
        revokeBtn.after(cancel);
        timer = setTimeout(reset, REVOKE_CONFIRM_MS);
        return;
      }
      reset();
      revokeBtn.disabled = true;
      revokeBtn.textContent = ACTION_LABELS.revoke.busy;
      try { await act(g, "revoke"); }
      finally {
        revokeBtn.disabled = false;
        revokeBtn.textContent = "Revoke";
      }
    });
    revokeBtn.classList.add("destructive");
    confirmWrap.append(revokeBtn);
    actions.append(confirmWrap);
  }

  li.append(head, el("p", { className: "grant-predicate", textContent: predicate(g) }), facts, actions, slot);
  return li;
}

function field(label: string, input: HTMLInputElement | HTMLSelectElement | HTMLTextAreaElement): HTMLLabelElement {
  const l = el("label", { className: "rule-field" });
  l.append(el("span", { textContent: label }), input);
  return l;
}

// proposalView is the preview a maintainer reads before saving: the exact predicate, the future
// pull requests it would match, what stays outside it, its expiry and how to revoke it, and what
// "merge once" does instead.
export function proposalView(p: Proposal): HTMLElement {
  const box = el("section", { className: "rule-preview" });
  const outside = el("ul");
  outside.append(...p.outside.map((o) => el("li", { textContent: o })));
  const pred = p.predicate;
  const expiry = el("p");
  expiry.append("Expires ", timeText(p.expiresAt), `. Revoke: ${p.revoke}.`);
  box.append(el("h3", { textContent: p.grant ? `Rule saved: ${p.grant.id.slice(0, 8)}` : "The rule, before it is saved" }),
    el("p", { className: "grant-predicate", textContent:
      `${pred.repository} · ${pred.class} · every caught file matches ${pred.files.join(" | ")}${pred.diffShape ? `, diff shape ${pred.diffShape}` : ""} · policy ${pred.policyHash}` }),
    el("h4", { textContent: "Future pull requests it would match" }), el("p", { textContent: p.matches }),
    el("h4", { textContent: "Still decided outside it" }), outside,
    expiry,
    el("p", { className: "grants-note", textContent: `Merge once instead: ${p.mergeOnce}.` }));
  return box;
}

// fillRule reads what the link leaves out, the policy's version and the files that waited, from the pull
// request's own decision. What cannot be read stays empty.
async function fillRule(pre: Partial<RuleRequest>, get: typeof fetch): Promise<Partial<RuleRequest>> {
  if (!pre.repository || !pre.class || !pre.pullRequest || (pre.policyHash && pre.caughtFiles?.length)) return pre;
  try {
    const t = await read<Timeline>(`/api/policy/repositories/${repoPath(pre.repository)}/decisions/${pre.pullRequest}`, get);
    const d = t.decisions.filter((x) => x.class === pre.class && x.reason === "approval_required").at(-1); // oldest first
    return { ...pre, policyHash: pre.policyHash || d?.resolved || "", caughtFiles: pre.caughtFiles?.length ? pre.caughtFiles : d?.approvalFiles ?? [] };
  } catch { return pre; }
}

// mountRule renders the form that saves a pull request's approval as a rule, filled in from its decision.
// Save sends the request that was previewed, never what the form holds since: an edit hides it until the
// next preview.
async function mountRule(root: HTMLElement, link: Partial<RuleRequest>, get: typeof fetch, saved: () => Promise<void>) {
  const heading = el("h2", { textContent: "Save an approval as a rule" });
  root.append(heading, loadingSkeleton(`Reading the decision on #${link.pullRequest || "?"}`, 1));
  const pre = await fillRule(link, get);
  root.replaceChildren(heading);
  // What the decision said is not the reader's to retype: only what is missing can be written.
  const text = (name: string, value: string, placeholder = "") => el("input", { name, value, placeholder, readOnly: value !== "", spellcheck: false, autocomplete: "off" });
  const repository = text("repository", pre.repository ?? "", "owner/name");
  const klass = text("class", pre.class ?? "", "docs-broad");
  const pr = text("pr", pre.pullRequest ? String(pre.pullRequest) : "");
  pr.type = "number";
  pr.min = "1";
  const policy = text("policy", pre.policyHash ?? "", "resolved= in the decision's comment");
  const caught = pre.caughtFiles ?? [];
  const files = el("textarea", { name: "files", rows: Math.min(8, Math.max(3, caught.length)), placeholder: "the files that waited, one a line", value: caught.join("\n"), readOnly: caught.length > 0, spellcheck: false, autocomplete: "off" });
  const shape = el("select", { name: "diffShape" });
  shape.append(...["", "links-only", "semver-patch", "semver-minor"].map((v) => el("option", { value: v, textContent: v || "any diff shape" })));
  const days = el("input", { name: "lifetimeDays", type: "number", min: "1", max: "365", value: "90", autocomplete: "off" });
  const out = el("div", { className: "rule-out" });
  out.setAttribute("role", "status");
  out.setAttribute("aria-live", "polite");
  const req = (): RuleRequest => ({ repository: repository.value.trim().toLowerCase(), class: klass.value.trim(), policyHash: policy.value.trim(),
    pullRequest: Number(pr.value), caughtFiles: files.value.split("\n").map((f) => f.trim()).filter(Boolean),
    diffShape: shape.value || undefined, lifetimeDays: Number(days.value) || undefined });
  let previewed: RuleRequest | undefined;
  let edits = 0; // a preview answered after an edit is of an older form
  const stale = () => {
    previewed = undefined;
    create.hidden = true;
    out.replaceChildren(el("p", { className: "grants-note", textContent: "The form changed: preview the rule again to save it." }));
  };
  const create = button("Save rule", "create", async () => {
    const rule = previewed;
    if (!rule) return;
    create.disabled = true;
    create.textContent = "Saving\u2026";
    try {
      const p = await createRule(rule, get);
      const done = el("p", { className: "rule-saved" });
      const open = outLink("open the pull request", `https://github.com/${repoPath(rule.repository)}/pull/${rule.pullRequest}`);
      done.append(`Rule saved. It does not merge #${rule.pullRequest}: `, open, " to decide it.");
      out.replaceChildren(done, proposalView(p));
      previewed = undefined;
      create.hidden = true;
      await saved();
    } catch (e) {
      out.append(el("p", { className: "grants-note", textContent: `Not saved: ${explainGrantError((e as Error).message)}` }));
    } finally {
      create.disabled = false;
      create.textContent = "Save rule";
    }
  });
  create.hidden = true;
  const preview = button("Preview rule", "preview", async () => {
    preview.disabled = true;
    preview.textContent = "Previewing\u2026";
    try {
      const [rule, at] = [req(), edits];
      const p = await previewRule(rule, get);
      if (at !== edits) return stale();
      out.replaceChildren(proposalView(p));
      previewed = rule;
      create.hidden = false;
    } catch (e) {
      out.replaceChildren(el("p", { className: "grants-note", textContent: `No preview: ${explainGrantError((e as Error).message)}` }));
      create.hidden = true;
    } finally {
      preview.disabled = false;
      preview.textContent = "Preview rule";
    }
  });
  const form = el("form");
  form.oninput = form.onchange = () => {
    edits++;
    if (previewed) stale();
  };
  form.onsubmit = (e) => {
    e.preventDefault();
    preview.click();
  };
  const waited = field("Files that waited", files);
  waited.classList.add("rule-files");
  const fields = el("div", { className: "rule-form" });
  fields.append(field("Repository", repository), field("Policy name", klass), field("Pull request", pr), field("Policy version", policy),
    waited, field("Diff shape", shape), field("Lifetime (days)", days));
  const actions = el("div", { className: "grant-actions" });
  actions.append(preview, create);
  form.append(fields, actions);
  actions.append(el("a", { href: "/policies/approval-memory", textContent: "Close" }));
  root.append(el("p", { textContent: "Next time a pull request touches only these files, under the same policy, it merges without asking. Preview the rule before saving it. Saving a rule merges nothing." }));
  if (!pre.policyHash || !caught.length) {
    root.append(el("p", { className: "notice rule-missing", textContent: "The files this pull request waited on are not known: it did not wait for its files, they could not be read, or its policy has changed since. A rule for an earlier policy matches nothing. Fill in what is missing, or start from another decision." }));
  }
  root.append(form, out);
}

// mountApprovalMemory renders the page into root and reads the list once; every action reads it again. A
// link that names a decision opens the form on it; otherwise the page lists the decisions to start from.
export function mountApprovalMemory(root: HTMLElement, get: typeof fetch = fetch): { refresh(): Promise<void> } {
  const search = el("input", { type: "search", placeholder: "Search rules", name: "q", spellcheck: false, autocomplete: "off" });
  search.setAttribute("aria-label", "Search rules");
  const status = el("select", { name: "status" });
  status.setAttribute("aria-label", "Filter by status");
  search.value = readQuery("q");
  status.append(el("option", { value: "", textContent: "any status" }), ...statuses.map((s) => el("option", { value: s, textContent: s })));
  status.value = statuses.includes(readQuery("status")) ? readQuery("status") : "";
  const exportLink = el("a", { href: "/api/approval-memory/export", textContent: "Export as YAML" });
  const note = el("div", { className: "grants-note" });
  note.setAttribute("role", "status");
  note.setAttribute("aria-live", "polite");
  const list = el("ul", { className: "grants" });
  const rule = el("section", { className: "rule" });
  const start = el("div", { className: "rule-from" });
  const from = ruleFromQuery(location.search);
  const linked = !!(from.repository || from.class || from.pullRequest);
  const filter = el("div", { className: "grants-filter" });
  filter.append(search, status, exportLink);
  filter.hidden = true; // until there is a rule to look for
  root.classList.add("approval-memory");
  root.replaceChildren(
    el("p", { textContent: "A rule covers its exact files, under one version of one live policy. CI, the policy's other conditions, its protected paths, its limits and its daily cap still apply." }),
    ...(linked ? [rule] : []), filter, note, list, ...(linked ? [] : [start]));

  let rules: boolean | undefined; // whether a rule is saved at all, undefined until a list without a filter says
  let starts: Starts | undefined;
  const drawStarts = () => { if (starts && rules !== undefined) start.replaceChildren(startsView(starts, rules)); };
  const readStarts = async () => {
    start.replaceChildren(loadingSkeleton("Reading recent decisions", 2));
    try { starts = await gatherStarts(get); drawStarts(); }
    catch {
      start.replaceChildren(renderFetchError("The recent decisions could not be read.", () => void readStarts()));
    }
  };

  let seq = 0;
  let searchTimer: ReturnType<typeof setTimeout> | undefined;

  const act = async (g: Grant, action: string) => {
    try {
      await moveGrant(g.id, action, { version: g.version }, get);
    } catch (e) {
      note.textContent = `${statusLabel(action)} refused: ${explainGrantError((e as Error).message)}`;
      return;
    }
    await refresh();
  };
  const refresh = async () => {
    clearTimeout(searchTimer);
    searchTimer = undefined;
    const reqSeq = ++seq;
    syncQuery({ q: search.value.trim(), status: status.value });
    try {
      const l = await fetchGrants(search.value.trim(), status.value, get);
      if (reqSeq !== seq) return;
      list.replaceChildren(...l.grants.map((g) => row(g, act, get)));
      const narrowed = !!(search.value.trim() || status.value);
      if (!narrowed && !l.unverified) rules = l.grants.length > 0;
      rules ||= rules === undefined || l.grants.length > 0; // a list cut short does not say there is none
      filter.hidden = !rules;
      if (l.unverified) note.replaceChildren(renderFetchError("Some repositories' access could not be verified: their rules are not listed.", () => void refresh()));
      else note.textContent = l.grants.length ? "" : rules ? "No rule matches." : linked ? "No rule yet." : "";
      drawStarts();
    } catch (e) {
      if (reqSeq !== seq) return;
      rules ??= true;
      drawStarts();
      note.replaceChildren(renderFetchError(explainGrantError((e as Error).message), () => void refresh()));
    }
  };
  search.oninput = () => {
    clearTimeout(searchTimer);
    searchTimer = setTimeout(() => void refresh(), 150);
  };
  search.onkeydown = (e) => {
    if (e.key === "Escape" && search.value) {
      search.value = "";
      void refresh();
    }
  };
  const onSlash = (e: KeyboardEvent) => {
    if (!search.isConnected) { document.removeEventListener("keydown", onSlash); return; }
    const t = e.target;
    if (e.key !== "/" || e.ctrlKey || e.metaKey || e.altKey) return;
    if (t instanceof HTMLElement && (["INPUT", "TEXTAREA", "SELECT"].includes(t.tagName) || t.isContentEditable)) return;
    e.preventDefault();
    search.focus();
  };
  document.addEventListener("keydown", onSlash);
  status.onchange = () => void refresh();
  void refresh();
  if (linked) void mountRule(rule, from, get, refresh);
  else void readStarts();
  return { refresh };
}
