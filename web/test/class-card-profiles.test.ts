// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from "vitest";
import { defaultWorkflowLine, workflowLines } from "../src/class-card";
import type { Catalogue } from "../src/settings";

// The catalogue of a repository with the shipped workflows, standard the default.
type Workflow = Catalogue["profiles"][string];
const workflow = (over: Partial<Workflow>): Workflow =>
  ({ template: "pair", roles: ["implementer", "reviewer"], tier: "standard", checks: true, testFirst: false, loop: "", description: "", offered: true, ceilingUSD: 5.1, ...over });

// A repository's catalogue with the shipped workflows, standard the default.
const catalogue = (): Catalogue => ({
  repository: "o/r", approveToMerge: true, maintainer: true, evaluation: { mode: "observe", controlPercent: 20 }, defaultWorkflow: "standard", classes: [],
  profiles: {
    quick: workflow({ template: "solo", roles: ["implementer"], description: "One implementer. For changes a check can verify.",
      path: ["implementer", "CI", "merge gate"], stages: [{ role: "implementer" }], stepUp: "standard", stepUpCeilingUSD: 5.1 }),
    standard: workflow({ description: "One implementer, one reviewer. The default.", path: ["implementer", "reviewer", "CI", "merge gate"],
      stages: [{ role: "implementer" }, { role: "reviewer", rounds: 2 }], stepUp: "careful", stepUpCeilingUSD: 13.6 }),
    careful: workflow({ description: "Planned first, judged before review. For wide or unclear tasks.", tier: "frontier", testFirst: true, ceilingUSD: 13.6,
      path: ["scoper", "tester", "implementer", "reviewer", "security-reviewer", "CI", "merge gate"],
      stages: [{ role: "scoper", maxParts: 4, approval: true }, { role: "tester", when: "repository.testFirst" },
        { role: "implementer", search: true, judge: "evidence", rounds: 2 }, { role: "reviewer", rounds: 2 }, { role: "security-reviewer" }] }),
  },
});

// text is each workflow as a person reads it, a line for each of its parts.
const text = (cat: Catalogue | null | undefined) => workflowLines(cat).map((item) =>
  [...item.children].flatMap((part) => part.matches("ol") ? [...part.children].map((stage) => `- ${stage.textContent}`) : [part.textContent]));

describe("a repository's workflows", () => {
  it("are its default, then every other one, each with its stages and where a failed task goes next", () => {
    expect(text(catalogue())).toEqual([
      ["standard (default) \u00b7 up to $5.10", "One implementer, one reviewer. The default.",
        "- Implementer", "- Reviewer: 2 rounds",
        "If it fails, moves to careful once, up to $13.60"],
      ["careful \u00b7 up to $13.60", "Planned first, judged before review. For wide or unclear tasks.",
        "- Planner: splits into up to 4 parts, waits for your approval on a Plan first task", "- Tests first",
        "- Implementer: with code search, judged before review, 2 rounds", "- Reviewer: 2 rounds", "- security-reviewer"],
      ["quick \u00b7 up to $5.10", "One implementer. For changes a check can verify.",
        "- Implementer",
        "If it fails, moves to standard once, up to $5.10"],
    ]);
  });
  it("show the roles they run when the factory does not say more", () => {
    const cat = catalogue();
    delete cat.profiles.careful.stages;
    delete cat.profiles.standard.stages;
    delete cat.profiles.standard.path;
    expect(text(cat)[0]).toEqual(["standard (default) \u00b7 up to $5.10", "One implementer, one reviewer. The default.", "- Implementer", "- Reviewer",
      "If it fails, moves to careful once, up to $13.60"]);
    expect(text(cat)[1].slice(2)).toEqual(["- Planner", "- Tests first", "- Implementer", "- Reviewer", "- security-reviewer"]);
  });
  it("say when triage chooses the stages, and when the default is not in the factory's list", () => {
    const cat = catalogue();
    cat.profiles = { ours: workflow({ template: "", roles: null, offered: false, notOffered: "no_template", ceilingUSD: 0 }) };
    cat.defaultWorkflow = "gone";
    expect(text(cat)).toEqual([["gone (default): not in the factory's list of workflows"], ["ours", "Triage chooses its stages for each task."]]);
  });
  it("are none without a catalogue", () => {
    expect(workflowLines(null)).toEqual([]);
    expect(workflowLines(undefined)).toEqual([]); // a broker that predates it
  });
});

describe("the default workflow", () => {
  const line = (defaultFrom?: string) => {
    const [p] = defaultWorkflowLine({ ...catalogue(), defaultWorkflow: "careful", defaultFrom });
    return { text: p.textContent, link: p.querySelector("a")?.href };
  };
  it("is the repository's own choice, from its file", () => {
    expect(line(".github/maku.yaml")).toEqual({ text: "Default workflow: careful, from .github/maku.yaml", link: undefined });
  });
  it("is the platform's, with where the repository can pick another", () => {
    expect(line("platform")).toEqual({
      text: "Default workflow: careful, from the platform. This repository can pick another in .github/maku.yaml. How to pick one \u2197",
      link: "https://maku.build/docs/reference/config/#a-repository-picks-its-workflow",
    });
  });
  it("says nothing of its origin when the factory does not, as one that would refuse the key", () => {
    expect(defaultWorkflowLine({ ...catalogue(), defaultWorkflow: "careful" })).toEqual([]);
    expect(defaultWorkflowLine(null)).toEqual([]);
  });
});
