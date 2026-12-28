// SPDX-License-Identifier: Apache-2.0

// A reusable policy, the repositories that bind it, and an editor built from presets and valid fields.
// The factory validates every preview; committing the resulting manifest remains a maintainer's job.
import { renderFetchError } from "./controls";
import { askInPlace } from "./confirm-box";
import { plural } from "./format";
import { explain, post, read } from "./settings-api";
import { fileActions, toYAML } from "./policy-editor";
import { backtestView, type Backtest } from "./backtest";
import { patternDetails } from "./policy-words";
import { FIELD_HELP, READ_ONLY, readOnlyWords } from "./policy-help";
import { checkedByLine, meaningNode, sentenceNode, type Sentence } from "./sentence";
import { policyExplainer } from "./policy-explainer";
import { policyGuide } from "./policy-guide";
import { INTROS } from "./intros";
import { loadingSkeleton } from "./states";
import { modeBadge, statePill } from "./badges";
import { settingsFrame } from "./settings";
import type { ThemeController } from "./theme";

export interface ConsumerStatus { repository: string; mode?: string; servedGeneration?: number; accepted: boolean; reason?: string }
// One repository's binding of the policy, read-only here and edited on the repository's page.
export interface BindingMeaning { repository: string; mode: string; meaning: Sentence; holdoutChecks?: string[]; protectedFiles?: string[] }
export interface PolicyReport {
  name: string; generation: number; spec: Record<string, unknown> & { description?: string; requires?: string[] };
  manifest: string; manifestPath: string;
  status: { observedGeneration?: number; consumerCount: number; currentCount: number; liveCount?: number; consumers?: ConsumerStatus[] };
  // The policy's sentence read alone, and each binding the caller reads (correctness signals CS7).
  meaning?: Sentence; bindings?: BindingMeaning[];
}
export interface ConsumerImpact { repository: string; mode: string; change: string; why?: string[]; resolves: boolean; reason?: string; servedMode?: string }
export interface PolicyPreview { valid: boolean; errors?: string[]; consumers?: ConsumerImpact[]; manifest?: string; manifestPath?: string; meaning?: Sentence }
type Spec = PolicyReport["spec"];

function el<K extends keyof HTMLElementTagNameMap>(tag: K, text?: string, cls?: string): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (text !== undefined) e.textContent = text;
  if (cls) e.className = cls;
  return e;
}

function table(head: string[], rows: (string | Node)[][], cls: string): HTMLTableElement {
  // A Why column with nothing in it would take half the width from the repository's name.
  const why = head.indexOf("Why");
  if (why >= 0 && rows.every((r) => !(r[why] instanceof Node) && !String(r[why] ?? "").trim())) {
    head = head.filter((_, i) => i !== why);
    rows = rows.map((r) => r.filter((_, i) => i !== why));
  }
  const t = el("table", undefined, `rooms settings-table ${cls}`);
  const tr = el("tr");
  for (const h of head) {
    const th = el("th", h);
    th.scope = "col";
    tr.append(th);
  }
  t.append(el("thead"), el("tbody"));
  t.tHead!.append(tr);
  for (const r of rows) {
    const row = el("tr");
    for (const [i, c] of r.entries()) {
      const td = el("td");
      td.dataset.label = head[i] ?? "";
      td.append(c);
      row.append(td);
    }
    t.tBodies[0].append(row);
  }
  return t;
}

export const countsWords = (p: PolicyReport) => plural(p.status.consumerCount, "repository", "repositories");

export function policiesTable(ps: PolicyReport[]): HTMLTableElement {
  return table(["Policy", "What it allows", "Repositories using it"], ps.map((p) => {
    const a = el("a", p.name);
    a.href = `/policies/policies/${encodeURIComponent(p.name)}`;
    return [a, p.meaning?.when ? sentenceNode(p.meaning.when, "policy-when", "span") : "", countsWords(p)];
  }), "policy-table");
}

export async function policyPage(app: HTMLElement, name: string, get: typeof fetch, theme?: ThemeController) {
  const main = settingsFrame(app, name, "/policies", theme, get,
    { crumbs: [{ label: "Repositories", href: "/policies" }, { label: `Policy: ${name}` }], intro: INTROS.policy });
  main.replaceChildren(loadingSkeleton("Loading the policy"));
  let p: PolicyReport;
  let catalog: PolicyReport[];
  let repositories: string[];
  try {
    const [policyRes, catalogRes, reposRes] = await Promise.all([
      read<PolicyReport>(`/api/policy/policies/${encodeURIComponent(name)}`, get),
      read<{ policies: PolicyReport[] }>("/api/policy/policies", get).then((x) => x.policies, () => undefined),
      read<{ repositories: string[] }>("/api/policy/repositories", get).then((x) => x.repositories, () => []),
    ]);
    p = policyRes;
    catalog = catalogRes ?? [p];
    repositories = reposRes;
  } catch (e) { main.replaceChildren(renderFetchError(explain(e instanceof Error ? e.message : String(e)), () => void policyPage(app, name, get, theme))); return; }
  main.replaceChildren();
  // The sentence the factory built, what checks the meaning, and the fields the form cannot edit.
  main.append(meaningNode(p.meaning));
  const checked = checkedByLine(p.meaning);
  if (checked) main.append(checked);
  main.append(policyExplainer());
  const fixed = readOnlyFields(p.spec);
  if (fixed) main.append(fixed);
  const patterns = Array.isArray(p.spec.allowedFiles) ? p.spec.allowedFiles as string[] : [];
  if (patterns.length) main.append(patternDetails(patterns));
  const certainty = el("details", undefined, "policy-certainty");
  certainty.append(el("summary", "How sure is this?"), el("p", countsWords(p), "policy-counts"));
  main.append(certainty);
  const definition = el("details", undefined, "policy-source");
  definition.append(el("summary", "Show the YAML"), el("pre", toYAML(p.spec), "policy-definition"));
  main.append(definition, el("h2", "Repositories using it"));
  const repoTable = repositoriesTable(p.bindings ?? [], p.status.consumers ?? [], repositories);
  if (!repoTable) main.append(el("p", "No repository you read binds this policy."));
  else main.append(repoTable);
  main.append(el("h2", "Edit this policy"), policyEditor(p, get, catalog, repositories));
}

function set(spec: Spec, key: string, value: unknown) {
  const empty = value === undefined || value === "" || value === false || (Array.isArray(value) && value.length === 0) || Number.isNaN(value);
  if (empty) delete spec[key];
  else spec[key] = value;
}
const lines = (v: string) => v.split("\n").map((x) => x.trim()).filter(Boolean);

type FieldKind = "text" | "list" | "number" | "boolean" | "approval" | "shape" | "evidence";
function field(spec: Spec, key: string, label: string, kind: FieldKind, changed: () => void): HTMLLabelElement {
  const l = el("label", undefined, "editor-field");
  l.dataset.key = key;
  const value = spec[key];
  let input: HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement;
  if (kind === "shape" || kind === "evidence") {
    input = el("select");
    const choices = kind === "shape" ? ["", "links-only", "semver-patch", "semver-minor", "added-entry"] : ["standard", "low"];
    for (const choice of choices) {
      const option = el("option", choice || "No required diff shape");
      option.value = choice;
      input.append(option);
    }
    input.value = String(value ?? (kind === "evidence" ? "standard" : ""));
    input.onchange = () => { set(spec, key, input.value); changed(); };
  } else if (kind === "boolean") {
    const checkbox = el("input");
    input = checkbox;
    checkbox.type = "checkbox";
    checkbox.checked = value === true;
    checkbox.onchange = () => { set(spec, key, checkbox.checked); changed(); };
  } else if (kind === "list" || kind === "approval") {
    input = el("textarea");
    input.rows = 2;
    input.spellcheck = false;
    input.autocomplete = "off";
    input.value = kind === "approval"
      ? ((value as { changedFiles: string[] }[] | undefined) ?? []).map((a) => a.changedFiles.join("\n")).join("\n\n")
      : ((value as string[] | undefined) ?? []).join("\n");
    input.oninput = () => {
      set(spec, key, kind === "approval" ? input.value.split(/\n\s*\n/).map(lines).filter((v) => v.length).map((v) => ({ changedFiles: v })) : lines(input.value));
      changed();
    };
  } else {
    input = el("input");
    input.type = kind === "number" ? "number" : "text";
    if (kind === "number") input.min = "0";
    else if (key !== "description") input.spellcheck = false;
    input.autocomplete = "off";
    input.value = value === undefined ? "" : String(value);
    input.oninput = () => { set(spec, key, kind === "number" && input.value !== "" ? Number(input.value) : input.value); changed(); };
  }
  input.name = key;
  input.dataset.field = key;
  l.append(el("span", label), input);
  if (FIELD_HELP[key]) l.append(sentenceNode(FIELD_HELP[key], "field-help", "span"));
  return l;
}

// editable says whether the form edits key: evidence only where a shape or an oracle allows low.
const editable = (spec: Spec, key: string) => key !== "evidence" ? false : !!(spec.diffShape || spec.oracle);

// readOnlyFields are the policy's fields the form does not edit, each in plain words with its help.
export function readOnlyFields(spec: Spec): HTMLElement | undefined {
  const ul = el("ul", undefined, "policy-readonly");
  for (const key of READ_ONLY) {
    const value = spec[key];
    if (editable(spec, key)) continue;
    if (key !== "evidence" && (value === undefined || value === null || (Array.isArray(value) && value.length === 0))) continue;
    const words = readOnlyWords(key, value);
    if (!words) continue;
    const li = el("li");
    li.dataset.key = key;
    li.append(sentenceNode(words, "readonly-words", "span"), sentenceNode(FIELD_HELP[key] ?? "", "field-help", "span"));
    ul.append(li);
  }
  return ul.children.length ? ul : undefined;
}

function sameRepo(a: string, b: string): boolean {
  const x = a.toLowerCase();
  const y = b.toLowerCase();
  return x === y || x.endsWith(`/${y}`) || y.endsWith(`/${x}`);
}

function repoLinkNode(repo: string, knownRepositories: string[]): string | Node {
  const full = repo.includes("/") ? repo : knownRepositories.find((r) => sameRepo(r, repo));
  if (!full) return repo;
  const a = el("a", repo);
  a.href = `/policies/${full.split("/").map(encodeURIComponent).join("/")}`;
  return a;
}

// repositoriesTable merges a policy's bindings and consumer statuses into one table, omitting empty
// optional columns so every repository appears once with its status and effective scope.
function repositoriesTable(bindings: BindingMeaning[], consumers: ConsumerStatus[], knownRepositories: string[]): HTMLTableElement | undefined {
  if (bindings.length === 0 && consumers.length === 0) return undefined;
  const matched = new Set<number>();
  interface Row {
    repository: string;
    mode: string;
    accepted?: boolean;
    reason: string;
    when?: string;
    checks: string[];
    protectedFiles: string[];
  }
  const merged: Row[] = [];
  for (const b of bindings) {
    const ci = consumers.findIndex((c, i) => !matched.has(i) && sameRepo(b.repository, c.repository));
    const c = ci >= 0 ? consumers[ci] : undefined;
    if (ci >= 0) matched.add(ci);
    merged.push({
      repository: b.repository,
      mode: b.mode || c?.mode || "",
      accepted: c?.accepted,
      reason: c?.reason ?? "",
      when: b.meaning?.when,
      checks: b.holdoutChecks ?? [],
      protectedFiles: b.protectedFiles ?? [],
    });
  }
  consumers.forEach((c, i) => {
    if (matched.has(i)) return;
    merged.push({
      repository: c.repository,
      mode: c.mode ?? "",
      accepted: c.accepted,
      reason: c.reason ?? "",
      checks: [],
      protectedFiles: [],
    });
  });

  const hasStatus = merged.some((r) => r.accepted !== undefined);
  const hasWhy = merged.some((r) => r.reason.trim() !== "");
  const hasWhen = merged.some((r) => !!r.when);
  const hasChecks = merged.some((r) => r.checks.length > 0);
  const hasProtected = merged.some((r) => r.protectedFiles.length > 0);

  const head = ["Repository", "Mode"];
  if (hasStatus) head.push("Status");
  if (hasWhy) head.push("Why");
  if (hasWhen) head.push("What it may change");
  if (hasChecks) head.push("Added checks");
  if (hasProtected) head.push("Added protected paths");

  const rows = merged.map((r) => {
    const cells: (string | Node)[] = [repoLinkNode(r.repository, knownRepositories), r.mode ? modeBadge(r.mode) : ""];
    if (hasStatus) cells.push(r.accepted === undefined ? "" : statePill(r.accepted ? "Accepted" : "Refused", r.accepted ? "ok" : "bad"));
    if (hasWhy) cells.push(r.reason);
    if (hasWhen) cells.push(r.when ? sentenceNode(r.when, "binding-when", "span") : "");
    if (hasChecks) cells.push(r.checks.join(", "));
    if (hasProtected) cells.push(r.protectedFiles.length ? pathsFold(r.protectedFiles) : "");
    return cells;
  });
  return table(head, rows, "consumers");
}

// pathsFold is a repository's added paths behind their count: a long list would push the table aside.
function pathsFold(paths: string[]): HTMLElement {
  const d = el("details");
  const ul = el("ul", undefined, "raw-pattern-list");
  for (const p of paths) {
    const li = el("li");
    li.append(el("code", p));
    ul.append(li);
  }
  d.append(el("summary", plural(paths.length, "path")), ul);
  return d;
}

// presets offers the shipped policies as starting points. Over unsaved edits, edited() true, taking one
// asks first: it replaces every field.
function presets(catalog: PolicyReport[], edited: () => boolean, use: (p: PolicyReport) => void): HTMLElement {
  const take = (b: HTMLElement, p: PolicyReport) => {
    if (!edited()) { use(p); return; }
    askInPlace(b, { title: "Replace your changes?", consequence: "Every field you edited here is replaced. Nothing is saved yet either way.",
      confirmLabel: "Replace", tone: "destructive", onConfirm: () => { use(p); return Promise.resolve(); } });
  };
  const box = el("section", undefined, "policy-presets");
  // The guided flow first (guidance surface 2): it ends here, in the editor, pre-filled.
  const guide = el("button", "Guide me: what kind of change?");
  guide.type = "button";
  guide.onclick = () => {
    const steps = policyGuide(catalog, (spec) => take(steps, { name: "", spec, meaning: undefined } as unknown as PolicyReport), 1, undefined,
      () => { steps.replaceWith(guide); guide.focus(); });
    guide.replaceWith(steps);
    steps.querySelector("h3")?.focus();
  };
  box.append(guide, el("h3", "Start from a shipped policy"));
  for (const p of catalog) {
    const item = el("details", undefined, "policy-preset");
    item.append(el("summary", p.name), meaningNode(p.meaning, "preset-sentence"));
    const yaml = el("details", undefined, "preset-yaml");
    yaml.append(el("summary", "Show the YAML"), el("pre", toYAML(p.spec)));
    const button = el("button", `Use ${p.name}`);
    button.type = "button";
    button.onclick = () => take(button, p);
    item.append(yaml, button);
    box.append(item);
  }
  return box;
}

// policyEditor edits real fields, never a mode or a repository-only field. Every preview is checked.
export function policyEditor(p: PolicyReport, get: typeof fetch, catalog: PolicyReport[] = [p], repositories: string[] = []): HTMLElement {
  const box = el("section", undefined, "policy-editor");
  let spec: Spec = structuredClone(p.spec);
  const out = el("div", undefined, "policy-preview");
  out.setAttribute("role", "status");
  out.setAttribute("aria-live", "polite");
  let isDirty = false; // unsaved: leaving the page asks
  let typed = false; // edited by hand since the last starting point: taking another asks
  const beforeUnload = (ev: BeforeUnloadEvent) => {
    if (!box.isConnected) {
      window.removeEventListener("beforeunload", beforeUnload);
      return;
    }
    if (!isDirty) return;
    ev.preventDefault();
    ev.returnValue = "";
  };
  if (typeof window !== "undefined") window.addEventListener("beforeunload", beforeUnload);
  // The editor's sentence is the factory's: the saved policy's until Check returns the edited one's.
  const sentence = el("div", undefined, "editor-sentence-box");
  let shown = p.meaning;
  const draw = () => {
    sentence.replaceChildren(...(shown ? [meaningNode(shown, "editor-sentence")] : []), el("p", "Check the change to see the sentence of the edited policy.", "editor-meta"));
    const changed = () => {
      isDirty = true;
      typed = true;
      out.replaceChildren();
    };
    const form = el("div", undefined, "policy-fields");
    for (const [key, label, kind] of [["description", "Purpose", "text"], ["allowedFiles", "Files it may change", "list"], ["maxPerDay", "Most merges a day", "number"]] as [string, string, FieldKind][]) {
      form.append(field(spec, key, label, kind, changed));
    }
    const shape = el("details", undefined, "policy-shape");
    shape.append(el("summary", "Shape and checks"));
    for (const [key, label, kind] of [["diffShape", "Required diff shape", "shape"], ["modifyOnly", "Edit files only", "boolean"], ["holdoutChecks", "Checks that must pass", "list"]] as [string, string, FieldKind][]) {
      shape.append(field(spec, key, label, kind, changed));
    }
    if (spec.diffShape === "added-entry") shape.append(field(spec, "companionFiles", "Files that may grow beside the entry", "list", changed));
    if (spec.diffShape === "added-entry" || spec.author) shape.append(field(spec, "requiredLabel", "Required label", "text", changed));
    form.append(shape);
    const expert = el("details", undefined, "policy-expert");
    expert.append(el("summary", "Expert"));
    for (const [key, label, kind] of [["maxPatchFiles", "Most files changed", "number"], ["maxModifiedLines", "Most lines changed", "number"],
      ["protectedFiles", "Files it must never touch", "list"], ["requiresApproval", "Changes that need approval", "approval"]] as [string, string, FieldKind][]) {
      expert.append(field(spec, key, label, kind, changed));
    }
    if (spec.diffShape || spec.oracle) expert.append(field(spec, "evidence", "Evidence required before promotion", "evidence", changed));
    if (spec.author) expert.append(field(spec, "releaseAgeCheck", "Release-age check", "text", changed));
    form.append(expert);
    const check = el("button", "Check the change", "primary");
    check.type = "button";
    check.onclick = async () => {
      check.disabled = true;
      check.textContent = "Checking\u2026";
      try {
        const pv = (await post(`/api/policy/policies/${encodeURIComponent(p.name)}/preview`, { spec }, get)) as PolicyPreview;
        if (pv.meaning) sentence.replaceChildren(meaningNode(pv.meaning, "editor-sentence"));
        out.replaceChildren(...previewOf(pv));
      } catch (e) { out.replaceChildren(el("p", explain(e instanceof Error ? e.message : String(e)), "notice")); }
      finally {
        check.disabled = false;
        check.textContent = "Check the change";
      }
    };
    const actions = el("div", undefined, "editor-actions");
    actions.append(check);
    if (repositories.length) {
      const repository = el("select");
      repository.name = "backtestRepository";
      for (const name of repositories) {
        const option = el("option", name);
        option.value = name;
        repository.append(option);
      }
      const label = el("label", undefined, "backtest-repository");
      label.append(el("span", "Backtest against"), repository);
      const backtest = el("button", "Backtest the last 30 days");
      backtest.type = "button";
      backtest.onclick = async () => {
        backtest.disabled = true;
        backtest.textContent = "Running\u2026";
        try {
          const bt = (await post(`/api/policy/repositories/${repository.value}/backtest`,
            { kind: "policy", policy: p.name, spec, since: "30d" }, get)) as Backtest;
          out.replaceChildren(...backtestView(bt));
        } catch (e) { out.replaceChildren(el("p", explain(e instanceof Error ? e.message : String(e)), "notice")); }
        finally {
          backtest.disabled = false;
          backtest.textContent = "Backtest the last 30 days";
        }
      };
      actions.append(label, backtest);
    }
    box.replaceChildren(el("p", "Choose a preset or edit the fields. Repository modes and parameters stay on each repository's page.", "editor-meta"),
      presets(catalog, () => typed, (next) => { typed = false; spec = structuredClone(next.spec); shown = next.meaning; isDirty = true; out.replaceChildren(); draw();
        box.querySelector<HTMLElement>(".policy-fields input, .policy-fields textarea")?.focus(); }),
      sentence, form, actions, out);
  };
  draw();
  return box;
}

function previewOf(pv: PolicyPreview): Node[] {
  if (!pv.valid) {
    const ul = el("ul", undefined, "preview-errors");
    for (const e of pv.errors ?? []) ul.append(el("li", e));
    return [el("p", "The factory refuses this policy:", "notice"), ul];
  }
  const out: Node[] = [];
  const path = pv.manifestPath ?? "mergepolicy.yaml";
  const actions = el("p", undefined, "file-actions");
  actions.append(...fileActions(() => pv.manifest ?? "", path, `Copy ${path}`));
  out.push(actions);
  const cs = [...(pv.consumers ?? [])].sort((a, b) => Number(b.mode === "live") - Number(a.mode === "live"));
  if (cs.length) out.push(table(["Repository", "Mode", "Change", "Why"], cs.map((c) => [c.repository, c.mode === "live" ? "LIVE" : c.mode,
    !c.resolves ? `does not resolve: ${c.reason ?? ""}` : c.reason ? `${c.change}, served in ${c.servedMode}: ${c.reason}` : c.change,
    (c.why ?? []).join("; ")]), "impact"));
  return out;
}
