// SPDX-License-Identifier: Apache-2.0

import { INTROS } from "./intros";
import { loadingSkeleton, renderFetchError } from "./states";
import { reasonText } from "./reasons";
import { statePill, toneOf } from "./badges";
import { SignInRequired } from "./api";
import { CRON_PRESETS, nextRuns, presetForCron } from "./cron-preview";
import { clockTime } from "./format";
import { personOf } from "./person";
import {
  el,
  explainRoutineError,
  externalLink,
  fetchRoutineDetail,
  formatCooldown,
  formatUSD,
  link,
  renderRoutineBadges,
  renderRoutineMetrics,
  renderSparkline,
  renderSparklineLegend,
  sparklineSummaryText,
  timeElement,
  type RoutineDetail,
  type RoutineTaskRun,
  type SkipRecord,
} from "./routines";
import { keepPlace } from "./keep";
import { readersNote, routineActs } from "./routine-actions";
import { checkWords, lastCheckNode } from "./routine-words";
import { settingsFrame } from "./settings";
import type { ThemeController } from "./theme";

const outcomeLabels: Record<string, string> = {
  accepted: "merged",
  merged_human: "merged (edited)",
  no_op: "no-op",
  closed: "closed",
  reverted: "reverted",
  failed: "failed",
  stopped: "stopped",
  rejected: "rejected",
};

function shortSHA(sha: string): string {
  return sha.length > 12 ? sha.slice(0, 12) : sha;
}

const DOW_PLURAL = ["Sundays", "Mondays", "Tuesdays", "Wednesdays", "Thursdays", "Fridays", "Saturdays"];
const DOW_SHORT = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
const DOW_MAP: Record<string, number> = {
  sun: 0, mon: 1, tue: 2, wed: 3, thu: 4, fri: 5, sat: 6,
};

function parseIntInRange(raw: string, min: number, max: number): number | null {
  if (!/^\d+$/.test(raw)) return null;
  const n = Number(raw);
  return n >= min && n <= max ? n : null;
}

function parseDowToken(raw: string): number | null {
  const lower = raw.toLowerCase();
  if (lower in DOW_MAP) return DOW_MAP[lower];
  if (!/^\d+$/.test(raw)) return null;
  const n = Number(raw);
  if (n === 7) return 0;
  return n >= 0 && n <= 6 ? n : null;
}

function pad2(n: number): string {
  return String(n).padStart(2, "0");
}

function describeCron(norm: string): string | null {
  const parts = norm.split(" ");
  if (parts.length !== 5) return null;
  const [minF, hourF, domF, monthF, dowF] = parts;

  if (monthF !== "*") return null;

  if (domF === "*" && dowF === "*") {
    const minStep = minF.match(/^\*\/(\d+)$/);
    if (minStep && hourF === "*") {
      const n = Number(minStep[1]);
      if (n === 1) return "Every minute";
      if (n > 1 && n < 60) return `Every ${n} minutes`;
    }
    const m = parseIntInRange(minF, 0, 59);
    if (m !== null) {
      if (hourF === "*") {
        return m === 0 ? "Every hour" : `Hourly at :${pad2(m)} UTC`;
      }
      const hourStep = hourF.match(/^\*\/(\d+)$/);
      if (hourStep) {
        const n = Number(hourStep[1]);
        if (n === 1) return m === 0 ? "Every hour" : `Hourly at :${pad2(m)} UTC`;
        if (n > 1 && n < 24) {
          return m === 0 ? `Every ${n} hours` : `Every ${n} hours at :${pad2(m)} UTC`;
        }
      }
    }
  }

  const m = parseIntInRange(minF, 0, 59);
  const h = parseIntInRange(hourF, 0, 23);
  if (m === null || h === null) return null;
  const at = `${pad2(h)}:${pad2(m)} UTC`;

  if (domF === "*") {
    if (dowF === "*") return `Daily at ${at}`;
    const dowLower = dowF.toLowerCase();
    if (dowF === "1-5" || dowLower === "mon-fri") return `Weekdays at ${at}`;
    if (dowF === "0,6" || dowF === "6,0" || dowLower === "sat,sun" || dowLower === "sun,sat") {
      return `Weekends at ${at}`;
    }
    const singleDow = parseDowToken(dowF);
    if (singleDow !== null) return `${DOW_PLURAL[singleDow]} at ${at}`;
    if (dowF.includes(",")) {
      const days = dowF.split(",").map(parseDowToken);
      if (days.every((d): d is number => d !== null) && days.length >= 2) {
        const names = days.map((d) => DOW_SHORT[d]);
        const joined = names.length === 2 ? `${names[0]} & ${names[1]}` : names.join(", ");
        return `${joined} at ${at}`;
      }
    }
    if (dowF.includes("-")) {
      const range = dowF.split("-");
      if (range.length === 2) {
        const start = parseDowToken(range[0]);
        const end = parseDowToken(range[1]);
        if (start !== null && end !== null && start < end) {
          return `${DOW_SHORT[start]}–${DOW_SHORT[end]} at ${at}`;
        }
      }
    }
    return null;
  }

  if (dowF === "*") {
    const dom = parseIntInRange(domF, 1, 31);
    if (dom !== null) return `Monthly on day ${dom} at ${at}`;
  }

  return null;
}

// localClock is a schedule's time of day on the reader's clock, at its next run: " · 08:15 your time",
// with "the day before" or "the next day" when the zone moves it. Empty for a schedule with no time
// of day, and for a reader in UTC.
function localClock(words: string, norm: string): string {
  if (!/\d\d:\d\d UTC$/.test(words)) return "";
  try {
    const [d] = nextRuns(norm, new Date(), 1);
    if (d.getTimezoneOffset() === 0) return "";
    const shift = Math.sign(Date.UTC(d.getFullYear(), d.getMonth(), d.getDate()) - Date.UTC(d.getUTCFullYear(), d.getUTCMonth(), d.getUTCDate()));
    return ` · ${clockTime(d)} your time${shift < 0 ? ", the day before" : shift > 0 ? ", the next day" : ""}`;
  } catch { return ""; }
}

export function formatCronFact(expr: string): string {
  const norm = expr.trim().replace(/\s+/g, " ");
  const desc = describeCron(norm);
  if (desc) return `${desc}${localClock(desc, norm)} (${norm})`;
  const id = presetForCron(norm);
  const preset = CRON_PRESETS.find((p) => p.id === id && p.cron !== "");
  return preset ? `${preset.label}${localClock(preset.label, norm)} (${norm})` : expr;
}

function person(raw?: string): HTMLElement | string {
  if (!raw) return "—";
  const span = el("span", personOf(raw));
  span.title = raw;
  return span;
}

function renderRunRow(run: RoutineTaskRun, prevRun: RoutineTaskRun | undefined): HTMLElement {
  const row = el("article", undefined, "routine-run-row");
  const head = el("div", undefined, "routine-run-head");
  const outcomeCode = run.outcome || run.phase;
  const badge = statePill(outcomeLabels[outcomeCode] ?? outcomeCode, toneOf(outcomeCode));
  head.append(el("span", run.name, "routine-run-name"), badge);
  if (run.reason) {
    head.append(el("span", reasonText(run.reason), "routine-run-reason"));
  }
  row.append(head);

  const meta = el("dl", undefined, "routine-run-meta");
  const addMeta = (label: string, val: string | Node) => {
    const item = el("div", undefined, "routine-run-meta-item");
    item.append(el("dt", label), el("dd"));
    item.lastElementChild!.append(val);
    meta.append(item);
  };

  addMeta("Created", timeElement(run.createdAt));

  const prAnchor = externalLink(run.prURL, run.prNumber ? `#${run.prNumber}` : "Pull request", "routine-mono");
  addMeta("PR", prAnchor ?? "—");

  addMeta("Room", run.roomRef ? link(`/r/${encodeURIComponent(run.roomRef)}`, run.roomRef, "routine-mono") : "—");

  const promptCell = el("span", undefined, "routine-prompt-cell");
  const shaChanged = Boolean(prevRun?.promptSHA && run.promptSHA && run.promptSHA !== prevRun.promptSHA);
  if (shaChanged) {
    const group = el("span", undefined, "prompt-sha-badge prompt-sha-group");
    group.dataset.promptChanged = "true";
    const shaCode = el("code", shortSHA(run.promptSHA!), "routine-mono");
    shaCode.title = run.promptSHA!;
    group.append(shaCode, el("span", " · prompt changed", "prompt-changed-label"));
    promptCell.append(group);
  } else {
    const shaBadge = el("code", run.promptSHA ? shortSHA(run.promptSHA) : "—", "prompt-sha-badge");
    if (run.promptSHA) shaBadge.title = run.promptSHA;
    promptCell.append(shaBadge);
  }
  addMeta("Prompt SHA", promptCell);

  addMeta("Requested by", person(run.requestedBy));
  addMeta("Cost", formatUSD(run.costUSD));

  row.append(meta);
  return row;
}

function renderSkipRow(sk: SkipRecord): HTMLElement {
  const row = el("li", undefined, "routine-skip-row");
  const head = el("div", undefined, "routine-skip-head");
  const words = checkWords(sk.reason).replace(/^skipped: /, "");
  head.append(timeElement(sk.at), el("span", words.charAt(0).toUpperCase() + words.slice(1)), el("code", sk.reason, "routine-skip-code"));
  if (sk.slotKey) {
    head.append(el("span", `slot ${sk.slotKey}`, "routine-skip-slot"));
  }
  row.append(head);
  return row;
}

export async function mountRoutineDetail(
  app: HTMLElement,
  owner: string,
  name: string,
  routine: string,
  get: typeof fetch = fetch,
  theme?: ThemeController,
): Promise<void> {
  const repo = `${owner}/${name}`;
  const main = settingsFrame(app, `${repo} · ${routine}`, "/routines", theme, get,
    { crumbs: [{ label: "Routines", href: "/routines" }, { label: `${repo} · ${routine}` }], intro: INTROS.routine });
  const notice = el("p", "", "routine-notice");
  notice.setAttribute("role", "status");
  notice.setAttribute("aria-live", "polite");
  notice.tabIndex = -1;
  const ask = el("div", undefined, "routine-ask");
  const body = el("div", undefined, "routine-detail-body");
  main.append(body);

  // patch: after an act, the page is redrawn from the routine as it now is, without passing by a skeleton;
  // it stands in when that read fails, since the act is done either way.
  let shown: RoutineDetail | undefined;
  const load = async (patch?: Partial<RoutineDetail>) => {
    if (!patch) body.replaceChildren(loadingSkeleton("Loading the routine"));
    let d: RoutineDetail;
    try {
      d = await fetchRoutineDetail(owner, name, routine, get);
    } catch (e) {
      if (e instanceof SignInRequired) {
        body.replaceChildren(el("p", "Signed out.", "notice"));
        return;
      }
      if (patch && shown) d = { ...shown, ...patch };
      else {
        body.replaceChildren(renderFetchError(explainRoutineError(e instanceof Error ? e.message : String(e)), () => void load()));
        return;
      }
    }
    shown = d;

    const summary = el("section", undefined, "routine-card routine-detail-summary");
    if (d.breakerState === "paused" || d.breakerState === "tripped") {
      summary.dataset.attention = "breaker";
    } else if (d.paused || d.breakerState === "half_open") {
      summary.dataset.attention = "paused";
    }

    const head = el("div", undefined, "routine-card-head");
    const info = el("div", undefined, "routine-title-wrap");
    info.append(el("h2", d.routine, "routine-detail-title"), el("span", d.repository, "routine-repo"));
    head.append(info, renderRoutineBadges(d));
    summary.append(head);

    if (d.description) {
      summary.append(el("p", d.description, "routine-desc"));
    }

    const facts = el("div", undefined, "routine-detail-facts");
    if (d.workflow) facts.append(el("span", `workflow: ${d.workflow}`, "routine-fact"));
    if (d.probeKind) facts.append(el("span", `probe: ${d.probeKind}`, "routine-fact"));
    if (d.cron) facts.append(el("span", `schedule: ${formatCronFact(d.cron)}`, "routine-fact"));
    if (d.maxCostUSD > 0) facts.append(el("span", `max cost: ${formatUSD(d.maxCostUSD)}`, "routine-fact"));
    if (d.cooldown) facts.append(el("span", `cooldown: ${formatCooldown(d.cooldown)}`, "routine-fact"));
    if (d.skill) facts.append(el("span", `skill: ${d.skill}`, "routine-fact"));
    if (d.paused && d.pausedBy) {
      const pauseSpan = el("span", undefined, "routine-fact");
      pauseSpan.append("paused by ", person(d.pausedBy));
      if (d.pausedAt) pauseSpan.append(" · ", timeElement(d.pausedAt));
      facts.append(pauseSpan);
    }
    const last = el("span", undefined, "routine-fact");
    last.append("last check: ", lastCheckNode(d.lastCheck));
    facts.prepend(last);
    if (d.promptSHA) {
      const sha = el("code", `prompt ${shortSHA(d.promptSHA)}`, "prompt-sha-badge");
      sha.title = d.promptSHA;
      facts.append(sha);
    }
    summary.append(facts);

    const sparkWrap = el("div", undefined, "routine-spark-row");
    sparkWrap.append(
      el("span", "14d", "routine-spark-label"),
      renderSparkline(d.sparkline),
      el("span", sparklineSummaryText(d.sparkline), "routine-spark-summary"),
    );
    const acts = el("div", undefined, "routine-actions");
    acts.append(...routineActs(d, get, {
      ask,
      say: notice,
      changed: load,
      back: () => (body.querySelector<HTMLElement>(".routine-actions button") ?? notice).focus(),
    }));
    summary.append(sparkWrap, renderSparklineLegend(), renderRoutineMetrics(d));
    const who = readersNote([d]);
    if (who) summary.append(el("p", who, "routine-readers"));
    summary.append(acts, ask, notice);

    const editPromptLink = externalLink(
      d.promptEditURL,
      "Edit prompt on GitHub",
      "routine-github-prompt-link",
      `Edit prompt on GitHub for ${d.routine} in ${d.repository}`,
    );
    const hasRepoPrompt = Boolean(d.promptExists && d.repoPromptText);
    const hasDefaultPrompt = Boolean(d.defaultPrompt);
    if (hasRepoPrompt || hasDefaultPrompt || editPromptLink) {
      const promptsWrap = el("div", undefined, "routine-prompts-wrap");
      if (editPromptLink) {
        const promptBar = el("div", undefined, "routine-prompt-pane-head");
        promptBar.append(el("span", "Prompt", "routine-spec-label"), editPromptLink);
        promptsWrap.append(promptBar);
      }
      if (hasRepoPrompt) {
        const repoPromptDet = el("details", undefined, "routine-prompt");
        repoPromptDet.append(
          el("summary", `Repository prompt (${d.promptPath || `.github/maku/upkeep/${d.routine}.md`})`),
          el("pre", d.repoPromptText!, "routine-prompt-text"),
        );
        promptsWrap.append(repoPromptDet);
      }
      if (hasDefaultPrompt) {
        const det = el("details", undefined, "routine-prompt");
        det.append(el("summary", "Default prompt"), el("pre", d.defaultPrompt!, "routine-prompt-text"));
        promptsWrap.append(det);
      }
      summary.append(promptsWrap);
    }

    const runsSection = el("section", undefined, "routine-runs");
    runsSection.append(el("h2", "Run history"));
    if (d.runs.length === 0) {
      runsSection.append(el("p", "No runs recorded yet."));
    } else {
      const list = el("div", undefined, "routine-runs-list");
      for (let i = 0; i < d.runs.length; i++) {
        list.append(renderRunRow(d.runs[i], d.runs[i + 1]));
      }
      runsSection.append(list);
    }

    const skipsSection = el("section", undefined, "routine-skips");
    skipsSection.append(el("h2", "Checks that started nothing"));
    if (d.skips.length === 0) {
      skipsSection.append(el("p", "None in the last 14 days."));
    } else {
      const list = el("ul", undefined, "routine-skips-list");
      for (const sk of d.skips) {
        list.append(renderSkipRow(sk));
      }
      skipsSection.append(list);
    }

    keepPlace(body, () => body.replaceChildren(summary, runsSection, skipsSection));
  };

  await load();
}
