// SPDX-License-Identifier: Apache-2.0

import { INTROS } from "./intros";
import { loadingSkeleton, renderFetchError } from "./states";
import { api, SignInRequired } from "./api";
import { copyButton } from "./copy";
import {
  CRON_PRESETS,
  nextRuns,
  presetForCron,
  validateCron,
} from "./cron-preview";
import { absoluteTime, grouped, utcTime } from "./format";
import { busy } from "./busy";
import { confirmBox } from "./confirm-box";
import { durationMs, durationText, goDuration } from "./go-duration";
import { fileActions } from "./policy-editor";
import { ROUTINE_DEFAULTS } from "./routine-defaults";
import {
  differences,
  fetchRoutineCatalog,
  type CatalogRepoCapability,
  type CatalogRoutine,
  type RoutineBreaker,
  type RoutineCatalogResponse,
} from "./routine-catalog";
import {
  el,
  explainRoutineError,
  externalLink,
  fetchRoutineDetail,
  formatCooldown,
  formatUSD,
  link,
  refusalCode,
  safeHTTPSURL,
  type RoutineDetail,
} from "./routines";
import { settingsFrame } from "./settings";
import type { ThemeController } from "./theme";

export const MAX_PROMPT_BYTES = 4096;
export const MAX_PROMPT_SECTIONS = 5;

export interface PromptValidation {
  valid: boolean;
  bytes: number;
  sections: number;
  hasVerify: boolean;
  verifyItems: number;
  error?: string;
}

export function validatePromptText(text: string): PromptValidation {
  const bytes = new TextEncoder().encode(text).length;
  if (bytes > MAX_PROMPT_BYTES) {
    return {
      valid: false,
      bytes,
      sections: 0,
      hasVerify: false,
      verifyItems: 0,
      error: `${bytes} bytes, at most ${MAX_PROMPT_BYTES}`,
    };
  }
  for (const ch of text) {
    const cp = ch.codePointAt(0)!;
    if ((cp <= 0x1f && cp !== 0x0a && cp !== 0x09) || (cp >= 0x7f && cp <= 0x9f) || /\p{Cf}/u.test(ch)) {
      return {
        valid: false,
        bytes,
        sections: 0,
        hasVerify: false,
        verifyItems: 0,
        error: `control or invisible character U+${cp.toString(16).toUpperCase().padStart(4, "0")}`,
      };
    }
  }

  let sections = 0;
  let verifyItems = 0;
  let inSection = "";
  let hasVerify = false;
  const lines = text.split("\n");
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    if (line.startsWith("## ")) {
      sections++;
      inSection = line.replace(/[ \t]+$/, "");
      if (inSection === "## Verify") hasVerify = true;
    } else if (line.startsWith("# ") && i === 0) {
      // Optional top-level title on line 1.
    } else if (inSection === "" && line.trim() !== "") {
      return {
        valid: false,
        bytes,
        sections,
        hasVerify,
        verifyItems,
        error: `line ${i + 1} stands before the first section`,
      };
    } else if (inSection === "## Verify" && (line.startsWith("- ") || line.startsWith("* ")) && line.slice(2).trim() !== "") {
      verifyItems++;
    }
  }

  if (sections > MAX_PROMPT_SECTIONS) {
    return {
      valid: false,
      bytes,
      sections,
      hasVerify,
      verifyItems,
      error: `${sections} sections, at most ${MAX_PROMPT_SECTIONS}`,
    };
  }
  if (!hasVerify) {
    return {
      valid: false,
      bytes,
      sections,
      hasVerify,
      verifyItems,
      error: "no ## Verify section",
    };
  }
  if (verifyItems === 0) {
    return {
      valid: false,
      bytes,
      sections,
      hasVerify,
      verifyItems,
      error: "## Verify lists no check",
    };
  }

  return { valid: true, bytes, sections, hasVerify, verifyItems };
}

export interface RoutineBindingPayload {
  name: string;
  mode: string;
  paused?: boolean;
  cron?: string;
  repoPrompt?: boolean;
  skill?: string;
  workflow?: string;
  dataClass?: string;
  probeWorkflow?: string;
  probeArtifact?: string;
  probeFile?: string;
  probeAuthor?: string;
  oracleClass?: string;
  protectedPaths?: string[];
  egress?: string[];
  maxOpenPRs?: number;
  maxCostUSD?: number;
  cooldown?: string;
  maxFindings?: number;
  breaker?: Partial<RoutineBreaker>;
}

export interface RoutinePreviewResponse {
  valid: boolean;
  errors?: string[];
  reason?: string;
  promptValid?: boolean;
  promptError?: string;
  yaml?: string;
  manifest?: string;
  manifestPath?: string;
}

type ProbeKey = "probeWorkflow" | "probeArtifact" | "probeFile" | "probeAuthor" | "oracleClass";

interface ProbeField { key: ProbeKey; label: string; example: string; needed?: boolean; fallback?: string }

// What each kind of routine reads (internal/factory/intake, runRoutineProbe): a field it does not read is not
// asked for. needed ones have no default, so they stay in sight.
const PROBE_FIELDS: Record<string, ProbeField[]> = {
  "actions-findings": [
    { key: "probeWorkflow", label: "CI workflow", example: "code-scan.yml", needed: true },
    { key: "probeArtifact", label: "CI artifact", example: "findings", fallback: ROUTINE_DEFAULTS.probeArtifact },
    { key: "probeFile", label: "Findings file", example: "findings.json", fallback: ROUTINE_DEFAULTS.probeFile },
  ],
  "dead-links": [{ key: "oracleClass", label: "Merge policy", example: "docs-links", needed: true }],
  "renovate-red": [{ key: "probeAuthor", label: "Pull request author", example: "renovate[bot]", fallback: "renovate[bot]" }],
  issues: [{ key: "probeAuthor", label: "Issue author", example: "runlore[bot]" }],
};
const TAKES_MANY = ["actions-findings", "dead-links"]; // the kinds that read maxFindings

const SHOW_YAML = "Check and show the YAML";

// What the catalog calls the things a repository cannot change.
const FIXED_BY_ROUTINE = ["CI workflow", "CI artifact", "Findings file", "Pull request author", "Issue author", "Issue title starts with", "Merge policy", "Never touches", "Same finding in a row"];

const MODE_CARDS: { value: "propose" | "draft" | "pr" | "disabled"; title: string; summary: string }[] = [
  { value: "propose", title: "Propose", summary: "Files an issue when it finds work. A maintainer starts it." },
  { value: "draft", title: "Draft PR", summary: "Opens a draft pull request." },
  { value: "pr", title: "Pull request", summary: "Opens a pull request. It merges by itself only under a live merge policy." },
  { value: "disabled", title: "Disabled", summary: "Does not run, on its schedule or by hand." },
];

// field is a labelled control as wide as what it holds, with an optional line under it.
function field(label: string, control: HTMLInputElement | HTMLSelectElement, hint = ""): HTMLElement {
  const row = el("div", undefined, "editor-field");
  const l = el("label", label);
  control.id = l.htmlFor = `routine-${control.name}`;
  const box = el("div", undefined, "routine-editor-control");
  box.append(control);
  if (hint) {
    const h = el("p", hint, "routine-editor-hint");
    h.id = `${control.id}-hint`;
    control.setAttribute("aria-describedby", h.id);
    box.append(h);
  }
  row.append(l, box);
  return row;
}

function extractBranchFromEditURL(editURL: string | undefined): string {
  if (!editURL) return "main";
  const m = editURL.match(/\/edit\/([^/]+)\//);
  return m ? decodeURIComponent(m[1]) : "main";
}

function githubPromptURL(
  owner: string,
  name: string,
  promptPath: string,
  promptExists: boolean | undefined,
  promptEditURL: string | undefined,
  isBound: boolean,
  draftValue = "",
): { url: string; label: string; isNew: boolean } {
  const branch = extractBranchFromEditURL(promptEditURL);
  const encOwner = encodeURIComponent(owner);
  const encName = encodeURIComponent(name);
  if (promptExists === false || (!isBound && promptExists === undefined)) {
    const base = `https://github.com/${encOwner}/${encName}/new/${encodeURIComponent(branch)}?filename=${encodeURIComponent(promptPath)}`;
    const withValue = draftValue ? `${base}&value=${encodeURIComponent(draftValue)}` : base;
    return {
      url: withValue.length <= 4000 ? withValue : base,
      label: "Create on GitHub",
      isNew: true,
    };
  }
  const fallback = `https://github.com/${encOwner}/${encName}/edit/${encodeURIComponent(branch)}/${promptPath.split("/").map(encodeURIComponent).join("/")}`;
  return {
    url: safeHTTPSURL(promptEditURL) ?? fallback,
    label: "Edit on GitHub",
    isNew: false,
  };
}

function renderPreviewOutput(pv: RoutinePreviewResponse): Node[] {
  const nodes: Node[] = [];
  if (!pv.valid) {
    const msg = pv.reason
      ? `This configuration was refused. ${explainRoutineError(pv.reason)}`
      : "This configuration was refused:";
    nodes.push(el("p", msg, "notice"));
    if (pv.errors && pv.errors.length > 0) {
      const ul = el("ul", undefined, "preview-errors");
      for (const err of pv.errors) {
        ul.append(el("li", err));
      }
      nodes.push(ul);
    }
  }

  if (pv.promptValid === false) {
    nodes.push(el("p", `Your instructions were refused: ${pv.promptError || "they are not valid"}`, "preview-prompt-error"));
  } else if (pv.promptValid === true) {
    nodes.push(el("p", "Your instructions are valid.", "preview-prompt-ok"));
  }

  if (pv.valid) {
    const text = pv.manifest ?? pv.yaml ?? "";
    const path = pv.manifestPath ?? "repository.yaml";
    const actions = el("p", undefined, "file-actions");
    actions.append(...fileActions(() => text, path, `Copy ${path}`));
    nodes.push(actions, el("pre", text, "routine-yaml-preview"));
  }
  return nodes;
}

function configureCodeInput(inp: HTMLInputElement): void {
  inp.spellcheck = false;
  inp.autocomplete = "off";
}

export async function mountRoutineEditor(
  app: HTMLElement,
  owner: string,
  name: string,
  routine: string,
  get: typeof fetch = fetch,
  theme?: ThemeController,
  search = "",
): Promise<void> {
  const repo = `${owner}/${name}`;
  const fromCatalog = new URLSearchParams(search).get("from") === "catalog";
  const here = `${repo} · ${routine}`;
  const crumbs = fromCatalog
    ? [{ label: "Routines", href: "/routines" }, { label: "Catalog", href: "/routines/catalog" }, { label: here }]
    : [{ label: "Routines", href: "/routines" },
        { label: here, href: `/routines/${encodeURIComponent(owner)}/${encodeURIComponent(name)}/${encodeURIComponent(routine)}` },
        { label: "Configure" }];
  const main = settingsFrame(app, `Configure · ${here}`, fromCatalog ? "/routines/catalog" : "/routines", theme, get, { crumbs, intro: INTROS.routineEditor });

  const notice = el("p", "", "routine-notice");
  notice.setAttribute("role", "status");
  notice.setAttribute("aria-live", "polite");
  const body = el("div", undefined, "routine-editor-body");
  main.append(notice, body);

  const load = async () => {
    body.replaceChildren(loadingSkeleton("Loading the routine", 4));
    const [detailRes, catalogRes] = await Promise.allSettled([
      fetchRoutineDetail(owner, name, routine, get),
      fetchRoutineCatalog(get),
    ]);

    let detail: RoutineDetail | undefined;
    let catalog: RoutineCatalogResponse | undefined;
    if (catalogRes.status === "fulfilled") {
      catalog = catalogRes.value;
    }

    if (detailRes.status === "fulfilled") {
      detail = detailRes.value;
    } else {
      if (detailRes.reason instanceof SignInRequired) {
        body.replaceChildren(el("p", "Signed out.", "notice"));
        return;
      }
      const errCode = detailRes.reason instanceof Error ? detailRes.reason.message : String(detailRes.reason);
      if (errCode !== "not_found") {
        body.replaceChildren(renderFetchError(explainRoutineError(errCode), () => void load()));
        return;
      }
      if (catalogRes.status === "rejected") {
        if (catalogRes.reason instanceof SignInRequired) {
          body.replaceChildren(el("p", "Signed out.", "notice"));
          return;
        }
        body.replaceChildren(renderFetchError(explainRoutineError(errCode), () => void load()));
        return;
      }
    }

    const spec: CatalogRoutine | undefined =
      detail?.spec ?? catalog?.routines.find((r) => r.name === routine);
    const cap: CatalogRepoCapability | undefined = catalog?.capabilities.find(
      (c) => c.repository.toLowerCase() === repo.toLowerCase(),
    );

    if (!detail && (!spec || !cap)) {
      body.replaceChildren(el("p", explainRoutineError("not_found"), "notice"));
      return;
    }

    const isBound = Boolean(detail);
    const canWrite = detail?.canWrite ?? cap?.canWrite ?? false;
    const uiWrite = detail?.uiWrite ?? catalog?.uiWrite ?? false;
    const definedIn = detail?.definedIn;
    const upkeepDailyUSD = detail?.upkeepDailyUSD ?? catalog?.upkeepDailyUSD ?? 0;
    const repoEgress = detail?.repoEgress ?? cap?.egress ?? [];
    const promptPath = detail?.promptPath || `.github/maku/upkeep/${routine}.md`;
    const initialRepoPromptText = detail?.repoPromptText ?? "";

    const editor = el("form", undefined, "routine-editor");
    editor.onsubmit = (ev) => ev.preventDefault();
    const byCommit = !uiWrite || definedIn === "gitops";
    const input = (name: string, value: string, size: number, placeholder = "") => {
      const e = el("input");
      Object.assign(e, { type: "text", name, value, size, placeholder, disabled: !canWrite });
      configureCodeInput(e);
      return e;
    };
    const number = (name: string, value: string, min: string, max: string, step = "1") => {
      const e = input(name, value, 6);
      Object.assign(e, { type: "number", min, max, step });
      return e;
    };
    const check = (name: string, text: string, checked: boolean): [HTMLLabelElement, HTMLInputElement] => {
      const l = el("label", undefined, "routine-editor-check");
      const e = el("input");
      Object.assign(e, { type: "checkbox", name, checked, disabled: !canWrite });
      l.append(e, el("span", text));
      return [l, e];
    };

    editor.append(el("p", !canWrite
      ? "You can look, not change anything here: that takes a maintainer with write access."
      : byCommit ? "You will get a YAML change to commit." : "Saving changes this routine at once.", "routine-editor-first"));
    const about = el("div", undefined, "routine-title-wrap");
    about.append(el("h2", routine, "routine-detail-title"), el("span", repo, "routine-repo"));
    editor.append(about);
    const description = detail?.description || spec?.description;
    if (description) editor.append(el("p", description, "routine-desc"));

    // Everything below the five fields; opened only when something in it differs from what it inherits.
    const advanced = el("details", undefined, "routine-advanced-details");
    advanced.append(el("summary", "Advanced"));

    // 1. Schedule.
    const schedSection = el("fieldset", undefined, "routine-editor-section");
    schedSection.append(el("legend", "Schedule"));
    const presetSelect = el("select");
    presetSelect.name = "cronPreset";
    presetSelect.disabled = !canWrite;
    for (const p of CRON_PRESETS) {
      const opt = el("option", p.label);
      opt.value = p.id;
      presetSelect.append(opt);
    }
    const initialCron = detail?.cron ?? "0 3 * * 1,4";
    const cronErrorId = `cron-err-${Math.random().toString(36).slice(2, 8)}`;
    const cronInput = input("cron", initialCron, 16, "0 3 * * 1,4");
    const cronField = field("Cron, in UTC", cronInput);
    cronInput.setAttribute("aria-describedby", cronErrorId);
    presetSelect.value = presetForCron(initialCron);

    let currentMode = detail?.mode || "propose";
    const [pausedLabel, pausedInput] = check("paused", "Paused: it starts nothing on its schedule. Run now still works.", Boolean(detail?.declarativePaused));
    const disabledHint = el("p", "It is paused or disabled, so nothing below runs yet.", "routine-editor-hint");
    const syncDisabledHint = () => { disabledHint.hidden = currentMode !== "disabled" && !pausedInput.checked; };
    syncDisabledHint();

    const previewWrap = el("div", undefined, "cron-preview-box");
    const previewLabel = el("p", "Next 3 checks", "routine-spec-label");
    const previewError = el("p", "", "cron-preview-error");
    previewError.id = cronErrorId;
    previewError.setAttribute("aria-live", "polite");
    previewError.hidden = true;
    const nextList = el("ol", undefined, "cron-next-runs");
    previewWrap.append(previewLabel, previewError, nextList);

    const refreshCronPreview = (): string | null => {
      const expr = cronInput.value;
      const err = validateCron(expr);
      if (err) {
        cronInput.setAttribute("aria-invalid", "true");
        previewError.hidden = false;
        previewError.textContent = err;
        nextList.replaceChildren();
        return err;
      }
      try {
        const runs = nextRuns(expr, new Date(), 3);
        cronInput.removeAttribute("aria-invalid");
        previewError.hidden = true;
        previewError.textContent = "";
        nextList.replaceChildren(
          ...runs.map((d) => {
            const li = el("li");
            li.append(el("span", absoluteTime(d.toISOString()), "cron-run-local"), el("code", utcTime(d.toISOString()), "cron-run-utc"));
            return li;
          }),
        );
        return null;
      } catch (e) {
        const msg = e instanceof Error ? e.message : String(e);
        cronInput.setAttribute("aria-invalid", "true");
        previewError.hidden = false;
        previewError.textContent = msg;
        nextList.replaceChildren();
        return msg;
      }
    };

    presetSelect.onchange = () => {
      const found = CRON_PRESETS.find((p) => p.id === presetSelect.value);
      if (found && found.cron) {
        cronInput.value = found.cron;
        refreshCronPreview();
      }
    };
    cronInput.oninput = () => {
      presetSelect.value = presetForCron(cronInput.value);
      refreshCronPreview();
    };
    refreshCronPreview();

    schedSection.append(field("How often", presetSelect), cronField, disabledHint, previewWrap);

    // 2. Mode.
    const modeSection = el("fieldset", undefined, "routine-editor-section");
    modeSection.append(el("legend", "Mode"));
    const modeGroup = el("div", undefined, "routine-mode-cards");
    const modeInputs: HTMLInputElement[] = [];
    for (const mc of MODE_CARDS) {
      const cardLabel = el("label", undefined, "routine-mode-card");
      const radio = el("input");
      Object.assign(radio, { type: "radio", name: "mode", value: mc.value, checked: currentMode === mc.value, disabled: !canWrite });
      const textWrap = el("span", undefined, "routine-mode-card-text");
      textWrap.append(el("strong", mc.title), el("span", mc.summary, "routine-mode-card-desc"));
      cardLabel.append(radio, textWrap);
      modeGroup.append(cardLabel);
      modeInputs.push(radio);
    }
    modeSection.append(modeGroup);

    // 3 and 4. What it may spend and hold open, then what this kind of routine cannot do without.
    const limits = el("fieldset", undefined, "routine-editor-section");
    limits.append(el("legend", "Limits"));
    const mostPRs = spec?.maxOpenPRs || 5;
    const mostCost = spec?.maxCostUSD ?? 0;
    const maxCostInput = number("maxCostUSD", String(detail?.maxCostUSD ?? spec?.maxCostUSD ?? ROUTINE_DEFAULTS.maxCostUSD), "0", mostCost ? String(mostCost) : "", "0.01");
    const maxPRsInput = number("maxOpenPRs", String(detail?.maxOpenPRs ?? spec?.maxOpenPRs ?? ROUTINE_DEFAULTS.maxOpenPRs), "1", String(Math.min(5, mostPRs)));
    limits.append(
      field("Cost limit per run, in $", maxCostInput,
        `${mostCost ? `At most ${formatUSD(mostCost)}. ` : ""}${upkeepDailyUSD > 0 ? `All routines together may spend ${formatUSD(upkeepDailyUSD)} a day.` : ""}`),
      field("Open pull requests", maxPRsInput, `At most ${Math.min(5, mostPRs)}. It starts nothing more while that many are open.`),
    );

    const probeKind = spec?.probeKind ?? detail?.probeKind ?? "none";
    const probeInputs = new Map<ProbeKey, HTMLInputElement>();
    const optional: HTMLElement[] = [];
    const reads = el("fieldset", undefined, "routine-editor-section");
    reads.append(el("legend", "What it reads"));
    for (const f of PROBE_FIELDS[probeKind] ?? []) {
      if (spec?.[f.key]) continue; // the routine itself sets it: listed below, never repeated
      const needed = f.needed || Boolean(spec?.requires?.includes(f.key)) || (probeKind === "issues" && !spec?.probeTitlePrefix);
      const now = detail?.[f.key] ?? "";
      const e = input(f.key, now === f.fallback ? "" : now, 24, f.example);
      const row = field(needed ? `${f.label} (required)` : f.label, e, !needed && f.fallback ? `Left empty: ${f.fallback}` : "");
      if (needed) reads.append(row);
      else optional.push(row);
      probeInputs.set(f.key, e);
    }

    // 5. Instructions.
    const promptSection = el("fieldset", undefined, "routine-editor-section");
    promptSection.append(el("legend", "Instructions"));
    const ghInfo = githubPromptURL(owner, name, promptPath, detail?.promptExists, detail?.promptEditURL, isBound, initialRepoPromptText);
    const ghLink = externalLink(ghInfo.url, ghInfo.label, "routine-github-prompt-link");
    const promptStatusId = `prompt-status-${Math.random().toString(36).slice(2, 8)}`;
    const promptTextarea = el("textarea");
    Object.assign(promptTextarea, { name: "repoPromptText", rows: 8, spellcheck: false, readOnly: !canWrite, value: initialRepoPromptText,
      placeholder: "## Goal\nWhat this routine is for.\n\n## Verify\n- A check it must pass\n" });
    promptTextarea.setAttribute("aria-describedby", promptStatusId);
    const promptLabel = el("label", `Your instructions, kept in ${promptPath}`, "routine-prompt-pane");
    promptLabel.append(promptTextarea);
    const promptStatus = el("p", "", "routine-prompt-status");
    promptStatus.id = promptStatusId;
    promptStatus.setAttribute("aria-live", "polite");
    const promptActs = el("div", undefined, "routine-prompt-pane-actions");
    const copyPromptBtn = copyButton("Copy", () => promptTextarea.value);
    copyPromptBtn.dataset.act = "copy-prompt";
    copyPromptBtn.setAttribute("aria-label", "Copy the instructions");
    promptActs.append(copyPromptBtn);
    if (ghLink) promptActs.append(ghLink);

    const updatePromptStatus = () => {
      const val = promptTextarea.value;
      if (ghLink && ghInfo.isNew) {
        const nextGH = githubPromptURL(owner, name, promptPath, detail?.promptExists, detail?.promptEditURL, isBound, val);
        const safe = safeHTTPSURL(nextGH.url);
        if (safe) ghLink.href = safe;
      }
      const res = val ? validatePromptText(val) : undefined;
      promptStatus.dataset.valid = res ? String(res.valid) : "empty";
      promptStatus.textContent = !res
        ? `Empty: it follows the routine's own instructions. Yours need a ## Verify section that lists its checks, in at most ${MAX_PROMPT_SECTIONS} sections and ${grouped(MAX_PROMPT_BYTES)} bytes.`
        : res.valid ? `Ready to commit: ${grouped(res.bytes)} of ${grouped(MAX_PROMPT_BYTES)} bytes.` : `Not usable yet: ${res.error}.`;
      if (res && !res.valid) promptTextarea.setAttribute("aria-invalid", "true");
      else promptTextarea.removeAttribute("aria-invalid");
    };
    promptTextarea.oninput = updatePromptStatus;
    updatePromptStatus();
    const own = detail?.defaultPrompt ?? spec?.defaultPrompt;
    const ownFold = el("details", undefined, "routine-prompt");
    ownFold.append(el("summary", "The routine's own instructions"), el("pre", own ?? "", "routine-prompt-text"));
    promptSection.append(promptLabel, promptStatus, promptActs, ...(own ? [ownFold] : []));

    // Advanced.
    const cooldownInput = input("cooldown", detail?.cooldown && durationMs(detail.cooldown) !== durationMs(spec?.cooldown ?? "0") ? durationText(detail.cooldown) : "", 10, "1 d");
    const cooldownError = el("p", "", "cron-preview-error");
    cooldownError.setAttribute("role", "alert");
    const cooldownField = field("Wait after a closed pull request", cooldownInput, `Left empty: ${formatCooldown(spec?.cooldown)}. Such as 1 d, 12 h or 90 min.`);
    cooldownField.lastElementChild!.append(cooldownError);
    const workflowInput = input("workflow", detail?.workflow && detail.workflow !== spec?.workflow ? detail.workflow : "", 16, spec?.workflow || "quick");
    const dataClassSelect = el("select");
    dataClassSelect.name = "dataClass";
    dataClassSelect.disabled = !canWrite;
    for (const [val, label] of [["", `The routine's own (${spec?.dataClass || "default"})`], ["public", "public"], ["internal", "internal"]] as const) {
      const opt = el("option", label);
      opt.value = val;
      opt.disabled = spec?.dataClass === "internal" && val === "public"; // a binding never widens it
      dataClassSelect.append(opt);
    }
    dataClassSelect.value = detail?.dataClass && detail.dataClass !== spec?.dataClass ? detail.dataClass : "";
    const skillInput = input("skill", detail?.skill ?? "", 24, "docs-link-fixer");
    const [repoPromptLabel, repoPromptInput] = check("repoPrompt", `Follow ${promptPath} when the repository has it`, detail ? detail.repoPrompt !== false : true);
    advanced.append(pausedLabel, repoPromptLabel, cooldownField,
      field("Workflow", workflowInput, `Left empty: ${spec?.workflow || "the repository's own"}`),
      field("Data class", dataClassSelect),
      field("Skill", skillInput, "The name of a folder in .agents/skills, if it should follow one."));

    let maxFindingsInput: HTMLInputElement | undefined;
    if (TAKES_MANY.includes(probeKind)) {
      const most = Math.min(16, spec?.maxFindings || 16);
      const inherited = spec?.maxFindings ?? ROUTINE_DEFAULTS.maxFindings;
      maxFindingsInput = number("maxFindings", detail?.maxFindings && detail.maxFindings !== inherited ? String(detail.maxFindings) : "", "1", String(most));
      advanced.append(field("Findings per task", maxFindingsInput, `Left empty: ${inherited}. At most ${most}.`));
    }
    advanced.append(...optional);

    const egressCheckboxes: { value: string; input: HTMLInputElement }[] = [];
    const egressCandidates = [...new Set([...(spec?.egress ?? []), ...repoEgress, ...(detail?.egress ?? [])])];
    const inheritedEgress = (spec?.egress ?? []).filter((e) => repoEgress.includes(e));
    if (egressCandidates.length > 0) {
      const egWrap = el("fieldset", undefined, "routine-egress-group");
      egWrap.append(el("legend", "Package registries it may reach"));
      const egList = el("div", undefined, "routine-egress-options");
      const initialEgress = new Set(detail?.egress ?? inheritedEgress);
      const specEgressSet = spec?.egress?.length ? new Set(spec.egress) : undefined;
      for (const eg of egressCandidates) {
        const allowed = repoEgress.includes(eg) && (!specEgressSet || specEgressSet.has(eg));
        const [lbl, cb] = check("egress", allowed ? eg : `${eg} (not allowed by the ${repoEgress.includes(eg) ? "routine" : "repository"})`, allowed && initialEgress.has(eg));
        cb.value = eg;
        cb.disabled = !canWrite || !allowed;
        egList.append(lbl);
        egressCheckboxes.push({ value: eg, input: cb });
      }
      egWrap.append(egList);
      advanced.append(egWrap);
    }
    const egressChosen = () => egressCheckboxes.filter((e) => e.input.checked).map((e) => e.value);

    const rtBreaker = spec?.breaker ?? ROUTINE_DEFAULTS.breaker;
    const breakerInput = (key: keyof RoutineBreaker, name: string, label: string, min: string, max: string, hint: string, step = "1") => {
      const now = detail?.breaker?.[key];
      const e = number(name, now !== undefined && now !== rtBreaker[key] ? String(now) : "", min, max, step);
      advanced.append(field(label, e, `Left empty: ${rtBreaker[key]}.${hint}`));
      return e;
    };
    const breakerTitle = el("h3", "When it pauses itself");
    advanced.append(breakerTitle);
    const brWindow = breakerInput("window", "breakerWindow", "Pull requests it counts", "1", "100", "");
    const brSamples = breakerInput("minSamples", "breakerMinSamples", "Counts from this many on", "1", "100", "");
    const brRate = breakerInput("minMergeRate", "breakerMinMergeRate", "Lowest share merged, 0 to 1", String(rtBreaker.minMergeRate), "1", " Not lower.", "0.05");
    const brClosed = breakerInput("maxConsecutiveClosed", "breakerMaxConsecutiveClosed", "Closed in a row", "1", String(rtBreaker.maxConsecutiveClosed), " Not higher.");
    const brFailed = breakerInput("maxConsecutiveFailures", "breakerMaxConsecutiveFailures", "Failed in a row", "1", String(rtBreaker.maxConsecutiveFailures), " Not higher.");

    const fixed = spec ? differences(spec).filter(([label]) => FIXED_BY_ROUTINE.includes(label)) : [];
    if (fixed.length > 0) advanced.append(el("p", `Set by the routine itself: ${fixed.map(([k, v]) => `${k.toLowerCase()} ${v}`).join("; ")}.`, "routine-editor-hint"));

    const changed = [cooldownInput, workflowInput, dataClassSelect, skillInput, maxFindingsInput, brWindow, brSamples, brRate, brClosed, brFailed,
      ...optional.map((o) => o.querySelector("input"))].some((e) => e?.value);
    advanced.open = changed || pausedInput.checked || !repoPromptInput.checked ||
      Boolean(detail?.egress) && egressChosen().sort().join() !== [...inheritedEgress].sort().join();
    editor.append(schedSection, modeSection, ...(reads.children.length > 1 ? [reads] : []), limits, promptSection, advanced);

    // 5. Preview, Cancel, Reset & Conditional Save actions (sticky bottom bar).
    const actionsBar = el("div", undefined, "editor-actions routine-editor-actions routine-editor-actions-sticky");
    const previewBtn = el("button", SHOW_YAML, byCommit ? "primary" : undefined);
    previewBtn.type = "button";
    previewBtn.dataset.act = "preview";
    previewBtn.disabled = !canWrite;
    actionsBar.append(previewBtn);

    let saveBtn: HTMLButtonElement | undefined;
    if (!byCommit) {
      saveBtn = el("button", "Save", "primary");
      saveBtn.type = "button";
      saveBtn.dataset.act = "save";
      saveBtn.disabled = !canWrite;
      actionsBar.append(saveBtn);
    }

    const cancelHref = fromCatalog || !isBound
      ? "/routines/catalog"
      : `/routines/${encodeURIComponent(owner)}/${encodeURIComponent(name)}/${encodeURIComponent(routine)}`;
    const cancelLink = link(cancelHref, "Cancel", "routine-configure-link");
    cancelLink.dataset.act = "cancel";
    actionsBar.append(cancelLink);

    const resetBtn = el("button", "Reset");
    resetBtn.type = "button";
    resetBtn.dataset.act = "reset";
    resetBtn.disabled = !canWrite;
    actionsBar.append(resetBtn);

    const dirtyIndicator = el("span", "Unsaved changes", "routine-dirty-indicator routine-paused-reason");
    dirtyIndicator.hidden = true;
    dirtyIndicator.setAttribute("role", "status");
    dirtyIndicator.setAttribute("aria-live", "polite");
    actionsBar.append(dirtyIndicator);

    const resetConfirmHost = el("div", undefined, "routine-inline-confirm-host");
    resetConfirmHost.hidden = true;
    actionsBar.append(resetConfirmHost);

    const previewOut = el("div", undefined, "routine-preview-output");
    previewOut.setAttribute("aria-live", "polite");

    let isDirty = false;
    const setDirty = (dirty: boolean) => {
      isDirty = dirty;
      dirtyIndicator.hidden = !dirty;
      if (!dirty) {
        resetConfirmHost.replaceChildren();
        resetConfirmHost.hidden = true;
      }
    };

    const beforeUnload = (ev: BeforeUnloadEvent) => {
      if (!editor.isConnected || !isDirty) return;
      ev.preventDefault();
      ev.returnValue = "";
    };
    if (typeof window !== "undefined") {
      window.addEventListener("beforeunload", beforeUnload);
    }

    const onFormEdited = () => {
      setDirty(true);
      previewOut.replaceChildren();
    };
    editor.addEventListener("input", onFormEdited);
    editor.addEventListener("change", onFormEdited);

    for (const radio of modeInputs) {
      radio.onchange = () => {
        if (radio.checked) currentMode = radio.value;
        syncDisabledHint();
      };
    }
    pausedInput.onchange = syncDisabledHint;

    resetBtn.onclick = () => {
      if (!isDirty) {
        void load();
        return;
      }
      const close = () => { resetConfirmHost.replaceChildren(); resetConfirmHost.hidden = true; resetBtn.focus(); };
      const box = confirmBox({
        title: "Discard your changes?",
        consequence: "Every field, your instructions included, goes back to what is saved.",
        confirmLabel: "Discard",
        tone: "destructive",
        onConfirm: async () => { setDirty(false); await load(); },
        onCancel: close,
      });
      resetConfirmHost.hidden = false;
      resetConfirmHost.replaceChildren(box);
      box.focus();
    };

    const buildBinding = (): RoutineBindingPayload => {
      const b: RoutineBindingPayload = {
        name: routine,
        mode: currentMode,
      };
      if (pausedInput.checked) b.paused = true;
      const cronVal = cronInput.value.trim();
      if (cronVal) b.cron = cronVal;
      if (!repoPromptInput.checked) b.repoPrompt = false;

      const skillVal = skillInput.value.trim();
      if (skillVal) b.skill = skillVal;
      const wfVal = workflowInput.value.trim();
      if (wfVal) b.workflow = wfVal;
      if (dataClassSelect.value) b.dataClass = dataClassSelect.value;

      const maxPRsVal = Number(maxPRsInput.value);
      if (maxPRsInput.value.trim() !== "" && !Number.isNaN(maxPRsVal)) b.maxOpenPRs = maxPRsVal;
      const maxCostVal = Number(maxCostInput.value);
      if (maxCostInput.value.trim() !== "" && !Number.isNaN(maxCostVal)) b.maxCostUSD = maxCostVal;

      const cooldownVal = goDuration(cooldownInput.value);
      if (cooldownVal) b.cooldown = cooldownVal;

      if (maxFindingsInput && maxFindingsInput.value.trim() !== "") {
        const mf = Number(maxFindingsInput.value);
        if (!Number.isNaN(mf)) b.maxFindings = mf;
      }

      for (const [key, inp] of probeInputs.entries()) {
        const v = inp.value.trim();
        if (v) b[key] = v;
      }

      const checkedEgress = egressChosen();
      if (checkedEgress.length > 0) b.egress = checkedEgress;

      const br: Partial<RoutineBreaker> = {};
      if (brWindow.value.trim() !== "") br.window = Number(brWindow.value);
      if (brSamples.value.trim() !== "") br.minSamples = Number(brSamples.value);
      if (brRate.value.trim() !== "") br.minMergeRate = Number(brRate.value);
      if (brClosed.value.trim() !== "") br.maxConsecutiveClosed = Number(brClosed.value);
      if (brFailed.value.trim() !== "") br.maxConsecutiveFailures = Number(brFailed.value);
      if (Object.keys(br).length > 0) b.breaker = br;

      return b;
    };

    const checkCooldown = (): boolean => {
      const bad = cooldownInput.value.trim() !== "" && goDuration(cooldownInput.value) === null;
      cooldownError.textContent = bad ? "Write a length of time, such as 1 d, 12 h or 90 min." : "";
      if (bad) cooldownInput.setAttribute("aria-invalid", "true");
      else cooldownInput.removeAttribute("aria-invalid");
      return !bad;
    };
    cooldownInput.onchange = checkCooldown;

    const ensureValid = (): boolean => {
      if (!checkCooldown()) {
        advanced.open = true;
        cooldownInput.focus();
        return false;
      }
      if (currentMode === "disabled") return true;
      const err = refreshCronPreview();
      if (err) {
        notice.dataset.tone = "bad";
        notice.textContent = `Fix the schedule before continuing: ${err}`;
        cronInput.focus();
        return false;
      }
      return true;
    };

    previewBtn.onclick = async () => {
      notice.replaceChildren();
      notice.dataset.tone = "";
      if (!ensureValid()) return;
      try {
        await busy(previewBtn, "Checking…", async () => {
        const binding = buildBinding();
        const promptText = promptTextarea.value;
        const payload = promptText ? { binding, promptText } : { binding };
        const r = await api(
          `/api/routines/${encodeURIComponent(owner)}/${encodeURIComponent(name)}/preview`,
          {
            method: "POST",
            credentials: "same-origin",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify(payload),
          },
          get,
        );
        if (!r.ok) throw new Error(await refusalCode(r));
        const pv = (await r.json()) as RoutinePreviewResponse;
        previewOut.replaceChildren(...renderPreviewOutput(pv));
        });
      } catch (e) {
        if (e instanceof SignInRequired) return;
        notice.dataset.tone = "bad";
        notice.textContent = explainRoutineError(e instanceof Error ? e.message : String(e));
      }
    };

    if (saveBtn) {
      saveBtn.onclick = async () => {
        notice.replaceChildren();
        notice.dataset.tone = "";
        if (!ensureValid()) return;
        try {
          await busy(saveBtn!, "Saving…", async () => {
          const binding = buildBinding();
          const r = await api(
            `/api/routines/${encodeURIComponent(owner)}/${encodeURIComponent(name)}/${encodeURIComponent(routine)}`,
            {
              method: "PUT",
              credentials: "same-origin",
              headers: { "Content-Type": "application/json" },
              body: JSON.stringify(binding),
            },
            get,
          );
          if (!r.ok) throw new Error(await refusalCode(r));
          setDirty(false);
          const promptEdited = promptTextarea.value !== initialRepoPromptText;
          notice.dataset.tone = "ok";
          notice.textContent = promptEdited
            ? `Saved ${routine}. Your instructions are not written to GitHub: commit them there.`
            : `Saved ${routine}.`;
          });
        } catch (e) {
          if (e instanceof SignInRequired) return;
          notice.dataset.tone = "bad";
          notice.textContent = explainRoutineError(e instanceof Error ? e.message : String(e));
        }
      };
    }

    actionsBar.append(notice); // beside the buttons it answers, not at the top of a long page
    editor.append(actionsBar);
    editor.append(previewOut);
    body.replaceChildren(editor);
  };

  await load();
}
