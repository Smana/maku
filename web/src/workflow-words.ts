// SPDX-License-Identifier: Apache-2.0

// A workflow in words: its stages, what each one does, and where a failed task goes next. The names in it come from a
// config: a caller sets these words as text, never as markup.

import { plural, usd } from "./format";
import type { CatalogueProfile } from "./settings";

// WorkflowStage is one stage as a repository's tasks run it (Go's offer.Stage). A setting left out is off.
export interface WorkflowStage {
  role: string;
  when?: string; // "repository.testFirst": it runs only where a repository asks for its tests first
  model?: string; effort?: string; // the workflow's own; left out, its tier's model and the harness's effort
  maxParts?: number; // the most parts the planner may split a task in
  approval?: boolean; // the plan of a Plan first task waits for a person
  search?: boolean;
  judge?: string; // "evidence" or a model
  rounds?: number; // how many times the judge or a reviewer may send the work back
}

const STAGE_NAMES = new Map([["scoper", "Planner"], ["tester", "Tests first"], ["implementer", "Implementer"], ["judge", "Judge"], ["reviewer", "Reviewer"]]);

// stageName is what a person calls a stage: a role of the platform's own keeps its name.
export const stageName = (role: string): string => STAGE_NAMES.get(role) ?? role;

// stageDoes is what a stage does here, in short phrases; none for one that only does its work.
export function stageDoes(s: WorkflowStage): string[] {
  return [
    s.maxParts ? `splits into up to ${s.maxParts} parts` : "",
    s.approval ? "waits for your approval on a Plan first task" : "",
    s.search ? "with code search" : "",
    s.judge ? "judged before review" : "",
    s.rounds ? plural(s.rounds, "round") : "",
  ].filter(Boolean);
}

type StepsUp = Pick<CatalogueProfile, "stepUp" | "stepUpAsks" | "stepUpCeilingUSD" | "escalation">;

// nextWorkflow is where a failed task goes next, or "" where a person takes it from there.
export function nextWorkflow(w: StepsUp): string {
  const moves = (to: string) => `${w.stepUpAsks ? "a maintainer can move it" : "moves"} to ${to} once`;
  if (w.stepUp) return `If it fails, ${moves(w.stepUp)}${w.stepUpCeilingUSD ? `, up to ${usd(w.stepUpCeilingUSD * 1e6)}` : ""}`;
  const budget = w.escalation?.outOfBudget, rounds = w.escalation?.notConverged; // the older form, a workflow for each reason
  if (budget && budget === rounds) return `If it runs out of budget or rounds, ${moves(budget)}`;
  return [budget && `If it runs out of budget, ${moves(budget)}`, rounds && `If it runs out of rounds, ${moves(rounds)}`].filter(Boolean).join(". ");
}

// pickedWorkflow is what nextWorkflow's "moves" leaves out on a page that lists workflows: whoever picked a task's
// workflow is asked first. "" where no workflow moves a task by itself.
export const pickedWorkflow = (all: StepsUp[]): string =>
  all.some((w) => !w.stepUpAsks && nextWorkflow(w)) ? "A task whose workflow you picked asks before it moves." : "";
