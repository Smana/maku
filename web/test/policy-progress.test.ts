// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from "vitest";
import { closest, closestFirst, compareRepositories, nextStep, nothingCounted } from "../src/policy-progress";
import type { ClassReport, Evidence, Report } from "../src/settings";
import { ev as full } from "./bound-fixture";

const ev = (over: Partial<Evidence> = {}) => full({ clean: 4, eligible: false, blockers: ["below_minimum"], ...over });
const none = () => ev({ clean: 0, shadow: { mergedUnchanged: 0, changed: 0, reverted: 0, autoMerged: 0, drill: 0, reviewers: null }, drill: "none", blockers: ["below_minimum", "no_drill"] });
const cls = (name: string, evidence: Evidence | undefined = ev(), over: Partial<ClassReport> = {}): ClassReport => ({ class: name, source: "", mode: "shadow", evidence, ...over });
const report = (repository: string, classes: ClassReport[], over: Partial<Report> = {}): Report => ({ repository, minimum: 20, classes, readAt: "", factory: "f", defaultBranch: "main",
  harnessProfiles: null, guardrails: {}, ...over });
const names = (r: Report) => closestFirst(r).map((c) => c.class);

describe("which policy is closest to going live", () => {
  it("puts an eligible one first, then the fewest decisions left, and breaks a tie by name", () => {
    const r = report("o/r", [cls("far"), cls("tie-b", ev({ clean: 3, minimum: 5 })), cls("tie-a", ev({ clean: 3, minimum: 5 })), cls("ready", ev({ clean: 20, eligible: true, blockers: [] }))]);
    expect(names(r)).toEqual(["ready", "tie-a", "tie-b", "far"]);
    expect(closest(r)?.class).toBe("ready");
  });
  it("prefers fewer blockers when the same number of decisions is left", () => {
    expect(names(report("o/r", [cls("a", ev({ blockers: ["below_minimum", "no_drill"] })), cls("b")]))).toEqual(["b", "a"]);
  });
  it("puts one with nothing counted after any that has a decision, and one that no decision can lift after both", () => {
    const r = report("o/r", [cls("stuck", ev({ clean: 19, blockers: ["Unchecked"] })), cls("empty", { ...none(), minimum: 5 }), cls("counted")]);
    expect(names(r)).toEqual(["counted", "empty", "stuck"]);
  });
  it("ends with the live ones, the unread, then those switched off, none of them on its way", () => {
    const r = report("o/r", [cls("off", ev(), { mode: "disabled" }), cls("reading", undefined, { evidence: undefined }), cls("live", ev(), { mode: "live" })]);
    expect(names(r)).toEqual(["live", "reading", "off"]);
    expect(closest(r)).toBeUndefined();
  });
  it("never counts a refused binding as on its way", () => {
    const r = report("o/r", [cls("docs", ev({ eligible: true }))], { bindings: [{ name: "docs", mode: "shadow", parameters: { name: "docs", mode: "shadow" }, accepted: false }] });
    expect(closest(r)).toBeUndefined();
  });
  it("orders repositories the same way, ties by name, those with nothing on its way last", () => {
    const rs = [report("o/live", [cls("x", ev(), { mode: "live" })]), report("o/b", [cls("x")]), report("o/a", [cls("x")]), report("o/near", [cls("x", ev({ clean: 19 }))])];
    expect(rs.sort(compareRepositories).map((r) => r.repository)).toEqual(["o/near", "o/a", "o/b", "o/live"]);
  });
});

describe("a policy's next step", () => {
  const step = (c: ClassReport, over: Partial<Report> = {}) => nextStep(report("o/r", [c], over), c).text;
  it("is the first thing that blocks it, and how many more there are", () => {
    expect(step(cls("a", ev({ clean: 19 })))).toBe("Needs 1 more decision you agree with");
    expect(step(cls("a", ev({ blockers: ["below_minimum", "no_drill", "bad_outcome"] })))).toBe("Needs 16 more decisions you agree with, and 2 more");
    expect(step(cls("a", ev({ blockers: ["Unchecked"] })))).toBe("Add a signal: nothing checks what its changes mean");
  });
  it("says what it is when nothing moves it", () => {
    expect(step(cls("a", ev(), { mode: "live" }))).toBe("Live: nothing to do");
    expect(step(cls("a", ev(), { mode: "disabled" }))).toBe("Off: decides nothing");
    expect(step(cls("a", undefined, { evidence: undefined }))).toBe("Reading its evidence\u2026");
    expect(step(cls("a", ev({ eligible: true, blockers: [] })))).toBe("Eligible: promote it to live");
  });
  it("is the open promotion pull request while there is one", () => {
    const promotions = [{ class: "a", kind: "raise", pullRequest: 93, branch: "b", head: "h", want: "w", openedBy: "m", openedAt: "", state: "open" }];
    expect(step(cls("a", ev({ eligible: true })), { repositoryStatus: { namespace: "n", generation: 1, status: { promotions } } })).toBe("Merge pull request #93 unchanged");
  });
});

it("knows a policy with nothing counted from one still being read", () => {
  expect(nothingCounted(cls("a", none()))).toBe(true);
  expect(nothingCounted(cls("a"))).toBe(false);
  expect(nothingCounted(cls("a", ev({ clean: 0, bad: 1 })))).toBe(false);
  expect(nothingCounted(cls("a", undefined, { evidence: undefined }))).toBe(false);
  expect(nothingCounted(cls("a", none(), { mode: "live" }))).toBe(false);
});
