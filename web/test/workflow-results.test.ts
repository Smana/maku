// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from "vitest";
import { workflowResults, type Figures, type Results } from "../src/workflow-results";

const now = Date.parse("2027-02-01T12:00:00Z");
const firstUsed = "2027-01-03T12:00:00Z";
const before: Figures = { tasks: 93, merged: 57, steppedUp: 36, steppedUpTo: "careful", typicalUSD: 0.63, typicalMinutes: 41 };
const since: Figures = { tasks: 20, merged: 12, steppedUp: 9, steppedUpTo: "careful", typicalUSD: 0.58, typicalMinutes: 38 };
const changed = (over: Partial<NonNullable<Results["lastChange"]>> = {}): Results =>
  ({ tasks: 113, merged: 69, lastChange: { from: "yours", firstUsed, before, since, ...over } });
const line1 = "Before: 57 of 93 merged (61%), 36 more moved on to careful. Typical cost $0.63, typical time 41 min.";
const since1 = "Since your change, first used on 3 Jan: ";
const text = (p: HTMLElement) => p.textContent?.replaceAll("\u00a0", " ");

describe("how a workflow has done", () => {
  it.each<[string, Results | undefined, string[]]>([
    ["in one line", before, ["57 of 93 merged (61%), 36 more moved on to careful. Typical cost $0.63, typical time 41 min."]],
    ["before and since a change", changed(), [line1, `${since1}12 of 20 merged, 9 more moved on to careful. $0.58, 38 min. Too few tasks to compare.`]],
    ["with enough tasks on both sides", changed({ since: { ...since, tasks: 80, merged: 52 } }), [line1, `${since1}52 of 80 merged (65%), 9 more moved on to careful. $0.58, 38 min.`]],
    ["with too few before", changed({ before: { tasks: 79, merged: 40 }, since: { tasks: 90, merged: 50 } }),
      ["Before: 40 of 79 merged (51%).", `${since1}50 of 90 merged. Too few tasks to compare.`]],
    ["since an upgrade", changed({ from: "shipped", since: { tasks: 1, merged: 1 } }), [line1, "Since an upgrade, first used on 3 Jan: 1 of 1 merged. Too few tasks to compare."]],
    ["when no task has run since", changed({ firstUsed: undefined, since: { tasks: 0, merged: 0 } }), [line1, "Since your change: no task has run yet."]],
    ["when none has ended since", changed({ since: { tasks: 0, merged: 0, steppedUp: 2, steppedUpTo: "careful" } }), [line1, `${since1}none has ended yet, 2 moved on to careful.`]],
    ["naming a value the first line has not", changed({ before: { tasks: 12, merged: 4 } }),
      ["Before: 4 of 12 merged.", `${since1}12 of 20 merged, 9 more moved on to careful. Typical cost $0.58, typical time 38 min. Too few tasks to compare.`]],
    ["with no percentage under 20 tasks", { tasks: 19, merged: 11 }, ["11 of 19 merged. Too few tasks to compare."]],
    ["with one from 20 on", { tasks: 20, merged: 11 }, ["11 of 20 merged (55%)."]],
    ["with the one typical value it has", { tasks: 2400, merged: 1200, typicalMinutes: 130 }, ["1,200 of 2,400 merged (50%). Typical time 2 h 10 min."]],
    ["when they moved on to several", { ...before, steppedUpTo: undefined }, ["57 of 93 merged (61%), 36 more moved on. Typical cost $0.63, typical time 41 min."]],
    ["when nothing has ended", { tasks: 0, merged: 0 }, ["No task has ended in it yet."]],
    ["when all moved on", { tasks: 0, merged: 0, steppedUp: 3, steppedUpTo: "careful" }, ["No task has ended in it yet, 3 moved on to careful."]],
    ["when most of its tasks had failed elsewhere", { tasks: 41, merged: 21, steppedIn: 21 }, ["21 of 41 merged (51%). It gets the harder tasks."]],
    ["when a few had", { tasks: 42, merged: 21, steppedIn: 21 }, ["21 of 42 merged (50%)."]],
    ["when the factory did not say", undefined, []],
  ])("%s", (_, results, want) => {
    expect(workflowResults(results, now).map(text)).toEqual(want);
  });

  it("ends the last line with who gets the harder tasks, and puts the merged count alone in bold", () => {
    const lines = workflowResults({ ...changed(), steppedIn: 100 }, now);
    expect(lines.map((p) => p.textContent?.endsWith(" It gets the harder tasks."))).toEqual([false, true]);
    expect(lines.map((p) => [...p.children].map((c) => `${c.tagName} ${c.textContent}`))).toEqual([["STRONG 57 of 93 merged"], ["STRONG 12 of 20 merged"]]);
  });

  it("keeps a time and a date on one line", () => {
    const [was, is] = workflowResults(changed(), now).map((p) => p.textContent);
    expect([was, is]).toEqual([expect.stringContaining("time 41\u00a0min."), expect.stringContaining("used on 3\u00a0Jan:")]);
  });

  it("sets a workflow's name as text", () => {
    const [p] = workflowResults({ ...before, steppedUpTo: '<img src="x" onerror="alert(1)">' }, now);
    expect(p.querySelector("img")).toBeNull();
    expect(p.textContent).toContain('moved on to <img src="x"');
  });
});
