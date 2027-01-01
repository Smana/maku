// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from "vitest";
import { nextWorkflow, pickedWorkflow, stageDoes, stageName, type WorkflowStage } from "../src/workflow-words";

describe("a stage in words", () => {
  it.each([
    ["scoper", "Planner"],
    ["tester", "Tests first"],
    ["implementer", "Implementer"],
    ["reviewer", "Reviewer"],
    ["security-reviewer", "security-reviewer"],
    ["constructor", "constructor"], // the platform's own names are data
  ])("names %s %s", (role, name) => {
    expect(stageName(role)).toBe(name);
  });

  it.each<[string, Omit<WorkflowStage, "role">, string[]]>([
    ["a split", { maxParts: 4 }, ["splits into up to 4 parts"]],
    ["a plan that a person approves", { approval: true }, ["waits for your approval on a Plan first task"]],
    ["code search", { search: true }, ["with code search"]],
    ["a judge of the evidence", { judge: "evidence", rounds: 2 }, ["judged before review", "2 rounds"]],
    ["a judge's model", { judge: "tier-standard" }, ["judged before review"]],
    ["one round", { rounds: 1 }, ["1 round"]],
    ["nothing set", { maxParts: 0, approval: false, search: false, judge: "", rounds: 0 }, []],
    ["what another page shows", { when: "repository.testFirst", model: "tier-light", effort: "low" }, []],
  ])("says what it does: %s", (_, stage, words) => {
    expect(stageDoes({ role: "any", ...stage })).toEqual(words);
  });
});

describe("where a failed task goes next", () => {
  it.each<[string, Parameters<typeof nextWorkflow>[0], string]>([
    ["the next workflow and its ceiling", { stepUp: "careful", stepUpCeilingUSD: 13.6 }, "If it fails, moves to careful once, up to $13.60"],
    ["a factory that prices nothing", { stepUp: "careful" }, "If it fails, moves to careful once"],
    ["a repository that asks first", { stepUp: "careful", stepUpCeilingUSD: 13.6, stepUpAsks: true },
      "If it fails, a maintainer can move it to careful once, up to $13.60"],
    ["an escalation to one workflow", { escalation: { outOfBudget: "deep", notConverged: "deep" } }, "If it runs out of budget or rounds, moves to deep once"],
    ["an escalation to two", { escalation: { outOfBudget: "deep", notConverged: "wide" } },
      "If it runs out of budget, moves to deep once. If it runs out of rounds, moves to wide once"],
    ["an escalation for one reason", { escalation: { outOfBudget: "", notConverged: "wide" }, stepUpAsks: true },
      "If it runs out of rounds, a maintainer can move it to wide once"],
    ["a person", {}, ""],
    ["a person, from an older factory", { escalation: null }, ""],
  ])("is %s", (_, workflow, words) => {
    expect(nextWorkflow(workflow)).toBe(words);
  });
  it.each<[string, Parameters<typeof pickedWorkflow>[0], string]>([
    ["asks first, where another task moves by itself", [{}, { stepUp: "careful" }], "A task whose workflow you picked asks before it moves."],
    ["needs no words where every task asks", [{ stepUp: "careful", stepUpAsks: true }], ""],
    ["needs no words where none moves", [{}, { escalation: null }], ""],
  ])("when you picked the workflow, %s", (_, workflows, words) => {
    expect(pickedWorkflow(workflows)).toBe(words);
  });
});
