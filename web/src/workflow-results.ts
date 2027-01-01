// SPDX-License-Identifier: Apache-2.0

// How a workflow has done, in one plain line, or two once its settings have changed: facts, and no verdict. The names in
// it come from a config, so they are set as text.

import { el } from "./controls";
import { span } from "./duration";
import { dayText, grouped, usd } from "./format";

// Figures and Results are Go's offer.Figures and offer.Results: the tasks that ended in a workflow, in the repositories
// the viewer reads.
export interface Figures {
  tasks: number; merged: number;
  steppedIn?: number; // of tasks, how many had failed in another workflow first
  steppedUp?: number; // how many failed here and moved on: they are not in tasks
  steppedUpTo?: string; // where they went, when it is one workflow
  typicalUSD?: number; typicalMinutes?: number; // the median merged task's
}
export interface Results extends Figures {
  lastChange?: { from: string; firstUsed?: string; before: Figures; since: Figures }; // from "shipped": an upgrade's
}

const PERCENT = 20; // fewer tasks have no percentage
const COMPARE = 80; // with fewer on either side of a change, even 20 points can be chance
const TOO_FEW = " Too few tasks to compare.";

const whole = (words: string) => words.replaceAll(" ", "\u00a0"); // never cut at the end of a line

const movedOn = (f: Figures, more = "") =>
  f.steppedUp ? `, ${grouped(f.steppedUp)}${more} moved on${f.steppedUpTo ? ` to ${f.steppedUpTo}` : ""}` : "";

// counted is f as a line's facts, the merged count first. named is whether its typical values say what they are.
function counted(f: Figures, percent: boolean, named = true): (string | Node)[] {
  const typical = [
    f.typicalUSD ? `${named ? "typical cost " : ""}${usd(f.typicalUSD * 1e6)}` : "",
    f.typicalMinutes ? `${named ? "typical time " : ""}${whole(span(f.typicalMinutes * 60_000))}` : "",
  ].filter(Boolean).join(", ");
  return [
    el("strong", { textContent: `${grouped(f.merged)} of ${grouped(f.tasks)} merged` }),
    percent ? ` (${Math.round(100 * f.merged / f.tasks)}%)` : "", movedOn(f, " more"), ".",
    typical && ` ${typical[0].toUpperCase()}${typical.slice(1)}.`,
  ];
}

// workflowResults is how a workflow has done, a paragraph for each line; none when the factory did not say.
export function workflowResults(r: Results | undefined, now: number = Date.now()): HTMLElement[] {
  if (!r) return [];
  const p = (...parts: (string | Node)[]) => {
    const line = el("p", { className: "workflow-results" });
    line.append(...parts);
    return line;
  };
  const harder = (r.steppedIn ?? 0) * 2 > r.tasks ? " It gets the harder tasks." : "";
  const c = r.lastChange;
  if (!c) {
    if (!r.tasks) return [p(`No task has ended in it yet${movedOn(r)}.`)];
    const few = r.tasks < PERCENT;
    return [p(...counted(r, !few), few ? TOO_FEW : "", harder)];
  }
  const few = Math.min(c.before.tasks, c.since.tasks) < COMPARE;
  const since = !c.firstUsed ? ["no task has run yet."]
    : !c.since.tasks ? [`none has ended yet${movedOn(c.since)}.`]
      : [...counted(c.since, !few, !c.before.typicalUSD || !c.before.typicalMinutes), few ? TOO_FEW : ""];
  const date = c.firstUsed ? `, first used on ${whole(dayText(c.firstUsed, now))}` : "";
  return [
    p("Before: ", ...counted(c.before, c.before.tasks >= PERCENT)),
    p(`Since ${c.from === "shipped" ? "an upgrade" : "your change"}${date}: `, ...since, harder),
  ];
}
