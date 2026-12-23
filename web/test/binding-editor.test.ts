// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from "vitest";
import { isSettings, mountSettings } from "../src/settings";
import { bindingEditor } from "../src/binding-editor";
import { boundPage, MANIFEST } from "./bound-fixture";

function fakeFetch(routes: Record<string, unknown>, calls: string[] = []): typeof fetch {
  return (async (input: RequestInfo | URL, init?: RequestInit) => {
    const path = String(input);
    calls.push(`${init?.method ?? "GET"} ${path}${init?.body ? " " + String(init.body) : ""}`);
    if (!(path in routes)) return new Response(JSON.stringify({ error: "not_found" }), { status: 404 });
    return new Response(JSON.stringify(routes[path]), { status: 200 });
  }) as typeof fetch;
}

describe("the binding editor (B4, B16)", () => {
  it("says why a binding that resolves is held, and in which mode it is served", async () => {
    const get = fakeFetch({ "/api/policy/repositories/Smana/ai-native-ref/preview": { valid: true, manifest: MANIFEST, bindings: [
      { name: "docs-links", mode: "live", resolves: true, change: "relaxation", servedMode: "shadow", reason: "Unchecked", message: "nothing checks what these changes mean" }] } }, []);
    const box = bindingEditor(boundPage().report, {}, true, get);
    [...box.querySelectorAll("button")].find((b) => b.textContent === "Check the bindings")!.click();
    await new Promise((r) => setTimeout(r, 0));
    expect(box.querySelector(".binding-results li")?.textContent).toBe("docs-links: live, served in shadow, relaxation: Unchecked: nothing checks what these changes mean");
  });

  it("edits a binding's parameters, never the policy's meaning, and copies the Repository manifest", async () => {
    const calls: string[] = [];
    const get = fakeFetch({ "/api/policy/repositories/Smana/ai-native-ref/preview": { valid: true, manifest: MANIFEST, manifestPath: "repository-ai-native-ref.yaml",
      bindings: [{ name: "docs-links", mode: "live", resolves: true, change: "unchanged" }, { name: "dead-links", mode: "shadow", resolves: false, reason: "MissingParameter", message: "monitor.flux needs a source" }] } }, calls);
    const p = boundPage();
    const box = bindingEditor(p.report, { "dead-links": { diffShape: "links-only", requires: ["allowedFiles"] } }, true, get);
    // The policy's diffShape is shown, and no field edits it.
    expect(box.textContent).toContain("diffShape: links-only");
    expect(box.querySelector('[data-key="diffShape"]')).toBeNull();
    expect(box.querySelector('[data-key="allowedFiles"]')).not.toBeNull();
    const mode = box.querySelector<HTMLInputElement>('input[aria-label="docs-links mode"], [role="radiogroup"][aria-label="docs-links mode"] input[value="live"]')!;
    mode.click();
    box.querySelector<HTMLButtonElement>("button.primary")!.click();
    await new Promise((r) => setTimeout(r, 0));
    expect(calls.at(-1)).toContain(`"kind":"binding"`);
    expect(calls.at(-1)).toContain(`{"name":"docs-links","mode":"live","holdoutChecks":["lint"]}`);
    expect(box.textContent).toContain("Copy repository-ai-native-ref.yaml");
    expect(box.textContent).toContain("dead-links: does not resolve: MissingParameter: monitor.flux needs a source");
    // The manifest to commit is shown as the factory built it, its spec.mergePolicies included.
    const shown = box.querySelector("pre.binding-manifest")!.textContent!;
    expect(shown).toBe(MANIFEST);
    expect(shown).toContain("mergePolicies:");
  });
  it("gives each binding's row the anchor its class card's pill links to", () => {
    const p = boundPage();
    const box = bindingEditor(p.report, {}, true, fetch);
    expect(box.querySelector("fieldset#binding-docs-links")?.getAttribute("data-binding")).toBe("docs-links");
  });
});

describe("routing (PR15)", () => {
  it("routes a policy's page before a repository's", async () => {
    expect(isSettings("/settings/merge-policies/policies/x")).toBe(true);
    const calls: string[] = [];
    await mountSettings(document.createElement("div"), "/settings/merge-policies/policies/x", fakeFetch({}, calls));
    expect(calls.filter((c) => c.includes("/api/policy/"))).toContain("GET /api/policy/policies/x");
    expect(calls.filter((c) => c.includes("/api/policy/repositories/policies/"))).toEqual([]);
    calls.length = 0;
    await mountSettings(document.createElement("div"), "/settings/merge-policies/Smana/runlore", fakeFetch({}, calls));
    expect(calls.filter((c) => c.includes("/api/policy/"))).toContain("GET /api/policy/repositories/Smana/runlore");
  });
});

describe("requiresApproval in the binding editor (review of #551)", () => {
  it("keeps each leaf apart: one block of patterns per leaf, a blank line between", async () => {
    const calls: string[] = [];
    const get = fakeFetch({ "/api/policy/repositories/Smana/ai-native-ref/preview": { valid: true, manifest: MANIFEST, manifestPath: "repository-ai-native-ref.yaml", bindings: [] } }, calls);
    const p = boundPage();
    p.report.bindings![0].parameters.requiresApproval = [{ changedFiles: ["^infra/"] }, { changedFiles: ["^security/", "^flux/"] }];
    const box = bindingEditor(p.report, {}, true, get);
    const area = box.querySelector<HTMLTextAreaElement>('textarea[data-field="docs-links requiresApproval"]')!;
    expect(area.getAttribute("aria-label")).toBeNull();
    expect(area.name).toBe("docs-links.requiresApproval");
    expect(area.spellcheck).toBe(false);
    expect(area.autocomplete).toBe("off");
    expect(box.querySelector(".binding-preview")?.getAttribute("role")).toBe("status");
    expect(box.querySelector(".binding-preview")?.getAttribute("aria-live")).toBe("polite");
    expect(area.value).toBe("^infra/\n\n^security/\n^flux/");
    area.value = "^infra/\n\n^security/\n^flux/\n\n^apps/";
    area.dispatchEvent(new Event("input"));
    box.querySelector<HTMLButtonElement>("button.primary")!.click();
    await new Promise((r) => setTimeout(r, 0));
    expect(calls.at(-1)).toContain(`"requiresApproval":[{"changedFiles":["^infra/"]},{"changedFiles":["^security/","^flux/"]},{"changedFiles":["^apps/"]}]`);
  });

  it("guards against accidental navigation when dirty and shows Checking… while in flight", async () => {
    let finish!: (r: Response) => void;
    const get = (() => new Promise<Response>((r) => { finish = r; })) as typeof fetch;
    const box = bindingEditor(boundPage().report, {}, true, get);
    document.body.append(box);
    try {
      const cleanEv = new Event("beforeunload", { cancelable: true });
      window.dispatchEvent(cleanEv);
      expect(cleanEv.defaultPrevented).toBe(false);

      const area = box.querySelector<HTMLTextAreaElement>('textarea[data-field="docs-links holdoutChecks"]')!;
      area.value = "lint\ntest";
      area.dispatchEvent(new Event("input"));

      const dirtyEv = new Event("beforeunload", { cancelable: true });
      window.dispatchEvent(dirtyEv);
      expect(dirtyEv.defaultPrevented).toBe(true);

      const check = box.querySelector<HTMLButtonElement>("button.primary")!;
      check.click();
      expect(check.disabled).toBe(true);
      expect(check.textContent).toBe("Checking\u2026");
      finish(new Response(JSON.stringify({ valid: true, manifest: MANIFEST, bindings: [] })));
      await new Promise((r) => setTimeout(r, 0));
      expect(check.disabled).toBe(false);
      expect(check.textContent).toBe("Check the bindings");
    } finally { box.remove(); }
  });
});
