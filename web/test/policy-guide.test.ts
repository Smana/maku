// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from "vitest";
import { KINDS, policyGuide } from "../src/policy-guide";

const catalog = [{ name: "docs", spec: { allowedFiles: ["^.+\\.mdx?$"], maxPatchFiles: 5, maxModifiedLines: 100, maxPerDay: 2, description: "served" } }];
const click = (root: HTMLElement, text: string) => [...root.querySelectorAll("button")].find((b) => b.textContent === text)!.click();

describe("the guided new-policy flow (correctness signals W7)", () => {
  it("reaches the editor for every kind that a policy can cover, with its signal or its shadow line", () => {
    for (const k of KINDS) {
      const used: Record<string, unknown>[] = [];
      const g = policyGuide(catalog, (spec) => used.push(spec));
      expect(g.querySelector("h3")?.textContent).toBe("What kind of change?");
      click(g, k.kind);
      expect(g.querySelector("h3")?.textContent).toBe("What can check its meaning?");
      expect(g.querySelector(".guide-says")?.textContent).toBe(k.says.replaceAll("`", ""));
      const next = [...g.querySelectorAll("button")].find((b) => b.textContent === "Next: where, and how much");
      if (!k.preset) {
        expect(next, k.kind).toBeUndefined();
        continue;
      }
      next!.click();
      expect(g.querySelector("h3")?.textContent).toBe("Where, and how much?");
      for (const f of g.querySelectorAll(".editor-field")) expect(f.querySelector(".field-help")?.textContent).toMatch(/\S/);
      click(g, "Open in the editor");
      expect(used, k.kind).toHaveLength(1);
    }
  });
  it("starts from the served policy of the preset's name, else from the template, and edits it", () => {
    const used: Record<string, unknown>[] = [];
    const g = policyGuide(catalog, (spec) => used.push(spec));
    click(g, "Prose");
    click(g, "Next: where, and how much");
    const lines = g.querySelector<HTMLInputElement>('.editor-field[data-key="maxModifiedLines"] input')!;
    lines.value = "60";
    lines.dispatchEvent(new Event("input"));
    click(g, "Open in the editor");
    expect(used[0]).toMatchObject({ description: "served", maxModifiedLines: 60 });
    const g2 = policyGuide(catalog, (spec) => used.push(spec));
    click(g2, "Configuration (alerts, values, manifests)");
    expect(g2.querySelector(".guide-says")?.textContent).toContain("Needs a test runner");
    click(g2, "Next: where, and how much");
    click(g2, "Open in the editor");
    expect(used[1]).toMatchObject({ requires: ["plan", "tests"] });
  });
  it("moves the focus to each step's heading, and names its fields as the editor does", () => {
    const g = policyGuide(catalog, () => {});
    document.body.append(g);
    const at = () => [document.activeElement?.tagName, document.activeElement?.textContent];
    expect(document.activeElement).toBe(document.body); // opening moves it, not building
    click(g, "Prose");
    expect(at()).toEqual(["H3", "What can check its meaning?"]);
    click(g, "Next: where, and how much");
    expect(at()).toEqual(["H3", "Where, and how much?"]);
    expect([...g.querySelectorAll(".editor-field")].map((l) => [l.querySelector("span")!.textContent, l.querySelector("input, textarea")!.hasAttribute("aria-label")]))
      .toEqual([["Files it may change", false], ["Most files changed", false], ["Most lines changed", false], ["Most merges a day", false]]);
    click(g, "Back");
    click(g, "Back");
    expect(at()).toEqual(["H3", "What kind of change?"]);
    g.remove();
  });
  it("has Close at every step when it can be closed", () => {
    let closed = 0;
    const g = policyGuide(catalog, () => {}, 1, undefined, () => { closed++; });
    click(g, "Close");
    click(g, "Prose");
    click(g, "Close");
    click(g, "Next: where, and how much");
    click(g, "Close");
    expect(closed).toBe(3);
  });
  it("promises no rule the factory does not apply yet", () => {
    for (const k of KINDS) expect(`${k.signal} ${k.says}`).not.toMatch(/one in five|factory\/wrong|never merges without you/i);
  });
});
