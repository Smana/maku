// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from "vitest";
import { bindingFieldValid, MEANING_KEYS } from "../src/policy-fields";
import { readOnlyFields } from "../src/policy-page";
import { durationWords, FIELD_HELP, readOnlyWords } from "../src/policy-help";
import { sentenceNode } from "../src/sentence";

describe("help lines (correctness signals W3)", () => {
  it("has one for every field a policy can hold", () => {
    for (const key of [...MEANING_KEYS, "requires"]) expect(FIELD_HELP[key], key).toMatch(/\S/);
    expect(FIELD_HELP.maxModifiedLines).toContain("`patch_too_large`");
    expect(FIELD_HELP.holdoutChecks).toContain("not that the change is right");
  });
  it("reads the fields the form does not edit", () => {
    expect(readOnlyWords("requires", ["plan", "tests"])).toBe("Tasks that touch these files run: a plan you approve and tests written before the change");
    expect(readOnlyWords("evidence", "low")).toBe("5 agreed decisions before promotion");
    expect(readOnlyWords("author", { adopt: { logins: ["renovate[bot]"], branches: ["^renovate/"] } })).toBe("Pull requests of renovate[bot] from branches starting renovate/");
    expect(readOnlyWords("oracle", { probe: "dead-links", maxFindings: 8 })).toBe("Detector `dead-links`, at most 8 findings a task, reported by the binding's workflow");
  });
  it("says what a proof lets differ and which runs count", () => {
    expect(readOnlyWords("proof", { kind: "rendered", allow: "versions", check: "proof", workflow: ".github/workflows/p.yaml" })).toBe(
      "Only versions may differ between the two renders: image tags and digests of the same repository, chart versions and version labels (on a pod template, not a bare `version` or `chart`). Reported by `proof`, from `.github/workflows/p.yaml`");
    expect(readOnlyWords("proof", { kind: "rendered", allow: "none" })).toBe("The two renders must be identical. Reported by the binding's check, from the binding's workflow file");
    expect(FIELD_HELP.proof).toContain("every run of the check on the commit, a fork's aside, must pass");
    expect(FIELD_HELP.proof).toContain("on the pull request's own branch");
  });
  it("shows a proof among the fields the form does not edit", () => {
    const li = readOnlyFields({ proof: { kind: "rendered", allow: "none" } })!.querySelector("li[data-key=proof]")!;
    expect(li.querySelector(".readonly-words")!.textContent).toMatch(/^The two renders must be identical\./);
  });
  it("offers a proof's place only where the policy leaves it open", () => {
    const offered = (proof?: object) => ["proofCheck", "proofWorkflow"].map((k) => bindingFieldValid(k, proof ? { proof } : {}));
    expect(offered()).toEqual([false, false]);
    expect(offered({ kind: "rendered", allow: "versions" })).toEqual([true, true]);
    expect(offered({ kind: "rendered", allow: "versions", check: "proof" })).toEqual([false, true]);
  });
  it("reads a Go duration", () => {
    expect([durationWords("30m0s"), durationWords("2h0m0s"), durationWords("168h0m0s"), durationWords("72h0m0s")]).toEqual(["30 min", "2 h", "7 days", "72 h"]);
  });
  it("renders the sentence without parsing HTML", () => {
    const n = sentenceNode("**Merges** `<b>x</b>` now");
    expect(n.querySelector("strong")!.textContent).toBe("Merges");
    expect(n.querySelector("code")!.textContent).toBe("<b>x</b>");
    expect(n.querySelector("b")).toBeNull();
  });
});
