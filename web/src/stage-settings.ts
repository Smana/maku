// SPDX-License-Identifier: Apache-2.0

// What may be set on a stage of a workflow, and what a change of it does, in words.

import { usd } from "./format";
import { stageName } from "./workflow-words";
import type { Stage, Workflow } from "./workflows-page";

// Choices are the models that a change may name (Go's offer.Choices).
export interface Choices { models: string[]; judges: string[]; modelLabels?: Record<string, string> }

const FALLBACK_MODEL_LABELS: Record<string, string> = {
  "agent-default": "coding agent's default",
  "tier-light": "light tier (fastest)",
  "tier-standard": "standard tier (balanced)",
  "tier-frontier": "frontier tier (most capable)",
};

// modelOptionLabel formats a model alias with a human-readable description for dropdown options.
export function modelOptionLabel(alias: string, labels?: Record<string, string>): string {
  const desc = labels?.[alias] || FALLBACK_MODEL_LABELS[alias];
  return desc ? `${alias} — ${desc}` : alias;
}

// Change is what a person tries on a stage (Go's config.StageChange). "" leaves a model to the budget and an effort to
// the coding agent; shipped is Maku's own stage, under the rest.
export interface Change {
  model?: string; effort?: string; split?: { maxParts: number }; checks?: boolean; search?: boolean; stall?: boolean;
  judge?: string; maxRounds?: number; shipped?: boolean;
}

// Setting is one setting of a stage: its name here, its value in words, and where it comes from; one that the stage
// does not take comes from nowhere. key is its name in a change and at its value there, and may are the values to try.
export interface Setting {
  name: string; value: string; from?: string;
  key?: keyof Change; at?: unknown; may?: [value: unknown, words: string][];
}

// modelWords is what a stage's runs run on: the size its workflow's budget gives, or the model a config names.
export function modelWords(s: Stage): string {
  const size = s.from.model === "budget" ? s.tier : s.model?.match(/^tier-(.+)$/)?.[1];
  return size ? `${size} model` : s.model ?? "";
}

const onOff = (on?: boolean) => on ? "on" : "off";
const splits = (parts?: number) => parts && parts > 1 ? `into up to ${parts} parts` : "never";
const upTo = (n: number, from: number) => Array.from({ length: n - from + 1 }, (_, i) => from + i);
const each = <V>(values: V[], words: (v: V) => string = String): [V, string][] => values.map((v) => [v, words(v)]);

// settingsOf is what may be set on stage role of w: the same list for every stage, so that two versions of one compare
// setting by setting. today is the workflow as it runs, when w is a change of it.
export function settingsOf(w: Workflow, role: string, { models, judges, modelLabels }: Choices = { models: [], judges: [] }, today = w): Setting[] {
  const find = (r: string, of = w) => of.stages?.find((x) => x.role === r);
  const s: Stage = find(role) ?? { role, from: {} }, judge = find("judge"), judged = !!find("judge", today);
  const named = (x: Stage) => modelWords(x) === x.model ? x.model : `${modelWords(x)} (${x.model})`;
  const budget = s.from.model === "budget", agent = s.from.effort === "agent"; // nothing names its model, or its effort
  const fixed = role === "implementer"; // a workflow sets neither
  const judgedBy = (name: string, none: string): Setting => ({
    name, value: judge ? named(judge) : none, from: (judge ?? find("implementer"))?.from.judge,
    key: "judge", at: judge?.model ?? "none", may: each(["none", ...judges], (j) => j === "none" ? none : modelOptionLabel(j, modelLabels)),
  });
  return [
    role === "judge" ? judgedBy("Model", "no judge") : {
      name: "Model", value: named(s), from: s.from.model, key: "model", at: budget ? "" : s.model,
      may: fixed ? [] : each(["", ...models], (m) => m ? modelOptionLabel(m, modelLabels) : (budget ? named(s) : `follow the budget (${s.tier} model)`)),
    },
    { name: "On private code", value: s.privateModel ?? "", from: s.privateModel && "private" },
    {
      name: "Effort", value: s.effort ?? "", from: s.from.effort, key: "effort", at: agent ? "" : s.effort,
      may: fixed ? [] : each(["", "low", "medium", "high"].filter((e) => !agent || e !== s.effort), (e) => e || (agent ? s.effort! : "the agent's own")),
    },
    {
      name: "Splits", value: splits(s.maxParts), from: s.from.split, key: "split", at: { maxParts: s.maxParts || 1 },
      may: each(upTo(5, 1).map((maxParts) => ({ maxParts })), (p) => splits(p.maxParts)),
    },
    { name: "Runs", value: s.when ? "only where a repository asks" : "always", from: s.from.when },
    { name: "Your checks", value: onOff(s.checks), from: s.from.checks, key: "checks", at: !!s.checks, may: each([true, false], onOff) },
    { name: "Code search", value: onOff(s.search), from: s.from.search, key: "search", at: !!s.search, may: each([true, false], onOff) },
    {
      name: "If it stalls", value: s.stallSteps ? `ends after ${s.stallSteps} steps without a commit` : "goes on",
      from: s.from.stallSteps === "yours" ? "yours" : s.from.stall, key: "stall", at: !!s.stallSteps,
      may: judged ? [] : each([true, false], (on) => !on ? "nothing" : s.stallSteps ? `a stop after ${s.stallSteps} steps` : "a stop"), // a judge needs it
    },
    judged || role !== "implementer" ? { name: "Judge", value: "" } : judgedBy("Judge", "none"), // one that is on is a stage of its own
    { name: "Rounds", value: String(s.rounds ?? 0), from: s.from.maxRounds, key: "maxRounds", at: s.rounds ?? 0, may: each(upTo(5, role === "judge" ? 1 : 0)) },
  ];
}

// names is whether a refused line is about setting key of stage role: the config's loader writes its path.
export function names(line: string, role: string, key: keyof Change): boolean {
  const paths = key === "model" ? [`models.${role}`] : key === "effort" ? [`effort.${role}`] : key === "split" ? [key]
    : [`${role}.${key}`, ...(role === "judge" ? [`implementer.${key}`] : [])];
  return line.split(/[^\w.-]+/).some((word) => paths.some((path) => `.${word}.`.includes(`.${path}.`)));
}

// Estimate is what changes do to the cost of a task (Go's stages.Estimate).
export interface Estimate { tasks: number; usdPerTask?: number; unknown?: { stage: string; name: string; unpriced?: string }[] }

const SETTINGS: Record<string, string> = { split: "splits", search: "code search", stall: "stall rule", maxRounds: "rounds" };

// estimateWords are an estimate in words: the first ones, to set in bold, then the rest.
export function estimateWords({ tasks, usdPerTask, unknown = [] }: Estimate): [string, string] {
  if (usdPerTask === undefined) {
    const unpriced = unknown.find((u) => u.unpriced)?.unpriced;
    if (!unknown.length) return ["The same cost per task", ": this changes nothing in what runs."];
    if (unpriced) return ["Maku can't estimate this", `: it has no price for ${unpriced}.`];
    if (unknown.some((u) => u.name === "model")) return ["Maku can't estimate this yet", ": no finished task shows how many tokens this stage uses."];
    return ["Maku can't estimate this", "."];
  }
  const size = Math.abs(usdPerTask) * 1e6, last = tasks === 1 ? "task" : `${tasks} tasks`;
  const rest = unknown.map((u) => [stageName(u.stage), u.name === "judge" ? "" : SETTINGS[u.name] ?? u.name, u.unpriced && `(no price for ${u.unpriced})`].filter(Boolean).join(" "));
  return [
    size < 10_000 ? "About the same cost per task" : `About ${usd(size)} ${usdPerTask < 0 ? "less" : "more"} per task`,
    `, if it uses as many tokens as in your last ${last}.${rest.length ? ` Maku can't estimate the rest: ${rest.join(", ")}.` : ""} This says nothing about quality.`,
  ];
}
