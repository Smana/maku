// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from "vitest";
import { defaultWorkflowLine, workflowLines } from "../src/class-card";
import type { Catalogue } from "../src/settings";

// The catalogue of a repository with three workflows, review-floor the default.
const catalogue = (): Catalogue => ({
  repository: "o/r", approveToMerge: true, maintainer: true, evaluation: { mode: "observe", controlPercent: 20 },
  defaultWorkflow: "review-floor",
  classes: [
    { name: "docs-links", description: "Dead links in docs", mode: "live", ceilingUSD: 2 },
    { name: "review", description: "Anything else", mode: "off", ceilingUSD: 8 },
  ],
  profiles: {
    "links-solo": { template: "solo", roles: ["implementer"], tier: "light", checks: false, testFirst: false, loop: "", description: "One file of links", ceilingUSD: 5.10, offered: true },
    "review-floor": { template: "", roles: null, tier: "", checks: true, testFirst: false, loop: "", description: "The default", ceilingUSD: 5.10, offered: false, notOffered: "no_template",
      escalation: { outOfBudget: "review-frontier", notConverged: "review-frontier" } },
    "review-frontier": { template: "pair", roles: ["implementer", "reviewer"], tier: "frontier", checks: true, testFirst: true, loop: "", description: "Several files", ceilingUSD: 13.60, offered: true },
  },
});
const lines = (cat: Catalogue | null | undefined = catalogue()) => workflowLines(cat);

describe("a repository's workflows", () => {
  it("are its default, then every other one, with roles, description, ceiling and escalation", () => {
    expect(lines()).toEqual([
      "Default review-floor: roles chosen at triage \u00b7 The default \u00b7 up to $5.10 \u00b7 out of budget goes to review-frontier; not converged goes to review-frontier",
      "links-solo: roles implementer \u00b7 One file of links \u00b7 up to $5.10",
      "review-frontier: roles implementer \u2192 reviewer \u00b7 Several files \u00b7 up to $13.60 \u00b7 tests first",
    ]);
  });
  it("list a list-form workflow's resolved stages, a scoper, a tester and a custom read role included", () => {
    const cat = catalogue();
    cat.profiles.thorough = { template: "pair", roles: ["implementer", "reviewer"], tier: "frontier", checks: true, testFirst: true, loop: "",
      description: "Tests first, then two reviews", ceilingUSD: 13.60, offered: true,
      path: ["scoper", "tester", "implementer", "reviewer", "security-reviewer", "CI", "merge gate"] };
    cat.profiles["links-solo"].path = ["scoper", "implementer", "CI", "merge gate"];
    expect(lines(cat)).toContain("links-solo: roles scoper \u2192 implementer \u00b7 One file of links \u00b7 up to $5.10");
    expect(lines(cat)).toContain("thorough: roles scoper \u2192 tester \u2192 implementer \u2192 reviewer \u2192 security-reviewer \u00b7 Tests first, then two reviews \u00b7 up to $13.60 \u00b7 tests first");
  });
  it("are none without a catalogue", () => {
    expect(workflowLines(null)).toEqual([]);
    expect(workflowLines(undefined)).toEqual([]); // a broker that predates it
  });
  it("say so when the default is not in the factory's list", () => {
    const cat = catalogue();
    cat.defaultWorkflow = "gone";
    expect(lines(cat)[0]).toBe("Default gone: not in the factory's list of workflows");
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
