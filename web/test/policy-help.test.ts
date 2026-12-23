// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from "vitest";
import { bindingEditor } from "../src/binding-editor";
import type { Report } from "../src/settings";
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
      "Only versions may differ between the two renders: image tags and digests of the same repository, chart versions and version labels. On a pod template, a label named just `version` or `chart` does not count. Reported by `proof`, from `.github/workflows/p.yaml`");
    expect(readOnlyWords("proof", { kind: "rendered", allow: "none" })).toBe("The two renders must be identical. Reported by the binding's check, from the binding's workflow file");
    for (const part of ["Every run of the check on the commit must pass", "Runs from a fork do not count", "on the pull request's own branch",
      "run on `pull_request`", "A missing, expired or unreadable report is `proof_unreadable`", "This form cannot remove `proof`"]) expect(FIELD_HELP.proof).toContain(part);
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
  it("keeps a proof's place on offer while the binding holds a value, so a leftover can be cleared", () => {
    const report = { bindings: [{ parameters: { name: "deps-minor", mode: "shadow", proofCheck: "old", proofWorkflow: ".github/workflows/old.yaml" } }] };
    const box = bindingEditor(report as unknown as Report, { "deps-minor": { diffShape: "semver-minor" } }, true, fetch);
    for (const key of ["proofCheck", "proofWorkflow"]) expect(box.querySelector(`[data-field="deps-minor ${key}"]`), key).not.toBeNull();
    expect(bindingFieldValid("proofCheck", { proof: { check: "p" } }, { proofCheck: "old" })).toBe(true);
    expect(bindingFieldValid("proofCheck", {}, {})).toBe(false);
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
