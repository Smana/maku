// SPDX-License-Identifier: Apache-2.0

import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { HOW_POLICIES_DECIDE } from "../src/generated/how-policies-decide";
import { DOCS_SECTION, explainerSource, policyExplainer } from "../src/policy-explainer";

describe("How merge policies decide (correctness signals W9)", () => {
  it("is the docs section, not a second copy", () => {
    const doc = readFileSync(join(__dirname, "..", "..", "website", "content", "docs", "use", "automation", "merge-policies.md"), "utf8");
    const heading = "## Holds, agreed, signal-checked\n";
    const rest = doc.slice(doc.indexOf(heading) + heading.length);
    const end = rest.indexOf("\n## ");
    expect(HOW_POLICIES_DECIDE, "run hack/docs.sh to regenerate").toBe(rest.slice(0, end < 0 ? undefined : end).trim());
  });
  it("names the pages Policies, not settings", () => {
    expect(HOW_POLICIES_DECIDE).not.toMatch(/settings\s+page/);
    expect(HOW_POLICIES_DECIDE).toContain("Policies page");
  });
  it("shows no raw shortcode: this section links by full URL", () => {
    expect(HOW_POLICIES_DECIDE).not.toContain("{{<");
  });
  it("renders the vocabulary, links the docs, and draws no diagram of its own", () => {
    const box = policyExplainer();
    expect(box.querySelector("summary")?.textContent).toBe("How merge policies decide");
    for (const word of ["holds", "correctness signal", "signal-checked", "unchecked", "agreed", "quiet", "regression", "wrong call"]) {
      expect(box.textContent).toContain(word);
    }
    expect(box.querySelector(`a[href="${DOCS_SECTION}"]`)).not.toBeNull();
    expect(box.textContent).not.toContain("flowchart");
    expect(box.textContent).not.toContain("[image:");
    expect(box.querySelector("img")).toBeNull();
    for (const a of box.querySelectorAll("a")) expect(a.getAttribute("href") ?? "").toMatch(/^https:\/\//);
  });
  it("points the docs' relative links at the docs", () => {
    expect(explainerSource("see [the stage](concepts/factory.md#the-tester-stage) and [here](#x)"))
      .toBe("see [the stage](https://maku.build/docs/concepts/factory/#the-tester-stage) and [here](https://maku.build/docs/use/automation/merge-policies/#x)");
  });
  it("promotes ### headings to h2 to avoid skipped heading levels and strips emoji", () => {
    const box = policyExplainer();
    expect(box.querySelector("h2")?.textContent).toBe("What checks the meaning");
    expect(box.querySelector("h3")).toBeNull();
    expect(box.textContent).not.toContain("\u{1F517}");
  });
});
