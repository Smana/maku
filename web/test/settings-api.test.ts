// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from "vitest";
import { conditionWords, differences, explain, explainRefusal, fileLine, moveLine, policyState, Refusal } from "../src/settings-api";
import type { Condition, Report } from "../src/settings";

const report = (over: Partial<Report> = {}, conds?: Condition[], authority = "central"): Report => ({
  repository: "o/r", minimum: 20, readAt: "", factory: "f", defaultBranch: "main", harnessProfiles: null, guardrails: {},
  classes: [{ class: "docs", source: "central", mode: "live" }],
  ...(conds ? { repositoryObject: "r", repositoryStatus: { namespace: "ns", generation: 1, status: { authority, conditions: conds } } } : {}),
  ...over,
});
const inSync = (status: string, reason?: string, message?: string): Condition => ({ type: "InSync", status, reason, message });

describe("policyState", () => {
  const cases: [string, Report, string][] = [
    ["no Repository", report(), "not-migrated"],
    ["authority central", report({}, [], "central"), "central"],
    ["status absent", report({ repositoryObject: "r" }), "central"],
    ["authority repository", report({}, [], "repository"), "repository"],
  ];
  for (const [name, r, want] of cases) it(name, () => expect(policyState(r)).toBe(want));
});

describe("conditionWords", () => {
  const st = (c: Condition) => report({}, [c]).repositoryStatus;
  const cases: [string, Condition, object][] = [
    ["accepted", { type: "Accepted", status: "True" }, { word: "Accepted", tone: "ok" }],
    ["refused", { type: "Accepted", status: "False", message: "bad" }, { word: "Refused", tone: "bad", message: "bad" }],
    ["in sync", inSync("True"), { word: "In sync with the repository's policy file", tone: "ok" }],
    ["diverges", inSync("False", "Diverges", "a; b"), { word: "Not in sync: 2 differences", tone: "warn", message: "a; b" }],
    ["read off", inSync("Unknown", "PolicyReadOff"), { word: "File not read", tone: "unknown" }],
    ["file invalid", inSync("False", "FileInvalid", "the repository's file is not valid"), { word: "Not in sync: file invalid", tone: "bad" }],
    ["more than five", inSync("False", "Diverges", "a; b; c; d; e; and 3 more"), { word: "Not in sync: 8 differences", tone: "warn" }],
    ["not read yet", inSync("Unknown", "NotRead"), { word: "Not compared yet", tone: "unknown" }],
    ["connected", { type: "Connected", status: "True" }, { word: "Connected", tone: "ok" }],
    ["not connected", { type: "Connected", status: "False", message: "no token" }, { word: "Not connected", tone: "bad", message: "no token" }],
    ["paused is the problem, not paused is fine", { type: "Paused", status: "True" }, { word: "Paused by an operator", tone: "warn" }],
    ["not paused", { type: "Paused", status: "False" }, { word: "Not paused", tone: "ok" }],
    ["private code", { type: "PrivateCode", status: "False" }, { word: "Private code not acknowledged", tone: "warn" }],
    ["config not served", { type: "ConfigValid", status: "Unknown" }, { word: "Configuration not checked yet", tone: "unknown" }],
    ["ready", { type: "Ready", status: "True" }, { word: "Ready", tone: "ok" }],
    ["routines refused", { type: "RoutinesValid", status: "False" }, { word: "Routines refused", tone: "bad" }],
    ["unknown type", { type: "Weird", status: "Maybe" }, { word: "Weird: Maybe", tone: "unknown" }],
  ];
  for (const [name, c, want] of cases) it(name, () => expect(conditionWords(st(c))).toMatchObject([want]));
  it("is empty without a status", () => expect(conditionWords(undefined)).toEqual([]));
});

describe("the policy file's name", () => {
  const old = ".github/agent-factory.yaml";
  it("is the one the factory read", () => {
    expect(fileLine(report({ filePath: old })).text).toBe(`The policies come from ${old}.`);
    expect(fileLine(report({ filePath: ".github/maku.yaml" })).text).toBe("The policies come from .github/maku.yaml.");
  });
  it("suggests the move from the old name only", () => {
    expect(moveLine(report({ filePath: old }))).toBe(
      "This file is .github/maku.yaml now. The old name is read until v0.80: `maku repo migrate o/r` opens the pull request that moves it.");
    for (const filePath of [undefined, "", ".github/maku.yaml"]) expect(moveLine(report({ filePath }))).toBeUndefined();
  });
});

describe("fileLine", () => {
  it("central in sync", () => {
    expect(fileLine(report({}, [inSync("True")]))).toEqual({ text: ".github/maku.yaml matches the Repository.", prominent: false });
  });
  it("central diverging names the count", () => {
    const l = fileLine(report({}, [inSync("False", "Diverges", "a; b")]));
    expect(l.text).toContain("2 places");
    expect(l.prominent).toBe(false);
  });
  it("repository authority with an invalid file is prominent", () => {
    const l = fileLine(report({}, [{ type: "RepositoryFileValid", status: "False" }], "repository"));
    expect(l.text).toContain("auto-merge is paused");
    expect(l.prominent).toBe(true);
  });
  // Each case is a status statuswriter writes; "matches" only when InSync is True.
  const central: [string, Condition[] | undefined, Partial<Report>, string][] = [
    ["no status", undefined, { repositoryObject: "r" }, ".github/maku.yaml has not been compared with the Repository yet (the Repository has no status yet)."],
    ["not read", [inSync("Unknown", "NotRead")], {}, ".github/maku.yaml has not been compared with the Repository yet (the file has not been read yet)."],
    ["not served", [inSync("Unknown", "NotServed")], {}, ".github/maku.yaml has not been compared with the Repository yet (the Repository is not served yet)."],
    ["read off", [inSync("Unknown", "PolicyReadOff")], {}, ".github/maku.yaml has not been compared with the Repository yet (the factory does not read repository files)."],
    ["file invalid", [{ type: "RepositoryFileValid", status: "False", reason: "Invalid" }, inSync("False", "FileInvalid", "the repository's file is not valid")], {},
      ".github/maku.yaml is invalid; the Repository serves the policies."],
    ["policy error", [inSync("True")], { policyError: "invalid" }, ".github/maku.yaml is invalid; the Repository serves the policies."],
    ["eight differences", [inSync("False", "Diverges", "a; b; c; d; e; and 3 more")], {}, ".github/maku.yaml differs from the Repository in 8 places; the Repository wins."],
  ];
  for (const [name, conds, over, want] of central) it(`central, ${name}`, () => expect(fileLine(report(over, conds))).toEqual({ text: want, prominent: false }));
  it("not migrated with a refused file says so, prominent", () => {
    expect(fileLine(report({ policyError: "invalid" }))).toEqual({ text: "The repository's policy file is invalid: the factory's own policies are shown.", prominent: true });
  });
  it("not migrated", () => {
    expect(fileLine(report())).toEqual({ text: "The policies come from .github/maku.yaml.", prominent: false });
  });
});

describe("differences", () => {
  const cases: [string | undefined, number][] = [[undefined, 0], ["", 0], ["a", 1], ["a; b", 2], ["a; b; c; d; e; and 3 more", 8], ["a; and more", 2]];
  for (const [m, n] of cases) it(`${m} -> ${n}`, () => expect(differences(m)).toBe(n));
});

describe("a refusal in words", () => {
  it("says what an unchecked refusal needs", () => {
    expect(explainRefusal(new Refusal("not_eligible", ["Unchecked"]))).toContain("Add a signal");
  });
  it("says a not_eligible's blockers with the class's counts, else in words that need none", () => {
    const err = new Refusal("not_eligible", ["below_minimum", "bad_outcome"]);
    expect(explainRefusal(err, { clean: 18, minimum: 20, bad: 2 })).toBe("Not eligible to promote: Needs 2 more decisions you agree with. " +
      "Merge unchanged the pull requests it would have merged. 2 wrong calls among its recent merges. The count restarted after the last one: promote again once enough decisions agree.");
    expect(explainRefusal(err)).toBe("Not eligible to promote: Needs more decisions you agree with. " +
      "Merge unchanged the pull requests it would have merged. Wrong calls among its recent merges. The count restarted after the last one: promote again once enough decisions agree.");
  });
  it("says promotion_unavailable's cause as the reference does, with its next step", () => {
    expect(explain("promotion_unavailable")).toBe("The factory could not be reached, or refused for a reason that is not about the promotion. " +
      "Retry later; if it persists, check the factory's logs and its connection to the broker.");
  });
});
