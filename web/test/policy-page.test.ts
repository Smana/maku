// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it, vi } from "vitest";
import { mountSettings } from "../src/settings";

const deadLinks = {
  name: "dead-links", generation: 4, manifestPath: "mergepolicy-dead-links.yaml",
  manifest: "apiVersion: maku.ogenki.io/v1alpha1\nkind: MergePolicy\nmetadata:\n  name: dead-links\nspec:\n  maxModifiedLines: 20\n",
  spec: { description: "Retargets dead external links.", maxModifiedLines: 20, diffShape: "links-only" },
  meaning: { signal: "links-only", prose: false, lead: "Would merge without you when", when: "an agent changes only link targets in Markdown, at most 20 lines",
    checkedBy: "the `links-only` shape: every changed line is a link target on the same host", notChecked: "what the new page says",
    text: "**Would merge without you when** an agent changes only link targets in Markdown, at most 20 lines. **Meaning checked by** the `links-only` shape: every changed line is a link target on the same host. **Not checked:** what the new page says." },
  status: { observedGeneration: 4, consumerCount: 2, currentCount: 1, liveCount: 0, consumers: [
    { repository: "ai-native-ref", mode: "shadow", servedGeneration: 3, accepted: false, reason: "MissingParameter" },
    { repository: "cloud-native-ref", mode: "shadow", servedGeneration: 4, accepted: true }] },
};

function fakeFetch(routes: Record<string, unknown>, calls: string[] = []): typeof fetch {
  return (async (input: RequestInfo | URL, init?: RequestInit) => {
    const path = String(input);
    calls.push(`${init?.method ?? "GET"} ${path}${init?.body ? " " + String(init.body) : ""}`);
    if (!(path in routes)) return new Response(JSON.stringify({ error: "not_found" }), { status: 404 });
    return new Response(JSON.stringify(routes[path]), { status: 200 });
  }) as typeof fetch;
}

describe("a policy's page", () => {
  it("leads with what it allows and puts definition and repository health after it", async () => {
    const app = document.createElement("div");
    await mountSettings(app, "/settings/merge-policies/policies/dead-links", fakeFetch({ "/api/policy/policies/dead-links": deadLinks }));
    expect(app.querySelector(".page-title")!.textContent).toBe("dead-links");
    const crumb = app.querySelector('nav.breadcrumb[aria-label="Breadcrumb"]');
    expect(crumb?.querySelector("a")?.getAttribute("href")).toBe("/policies");
    expect(crumb?.textContent).toContain("Policy: dead-links");
    expect(app.querySelector(".policy-counts")!.textContent).toBe("2 repositories");
    // W1: the page prints the factory's sentence verbatim, Markdown rendered, never rebuilt.
    expect(app.querySelector(".policy-sentence")!.textContent).toBe(deadLinks.meaning.text.replaceAll("**", "").replaceAll("`", ""));
    expect(app.querySelector(".policy-sentence strong")!.textContent).toBe("Would merge without you when");
    // No duplicate "Meaning checked by" line when the factory sentence already includes it.
    expect(app.querySelector(".policy-meaning")).toBeNull();
    expect(app.querySelector(".policy-definition")!.textContent).toContain("Retargets dead external links.");
    const ths = [...app.querySelectorAll<HTMLTableCellElement>("table.consumers thead th")];
    expect(ths.every((th) => th.scope === "col")).toBe(true);
    const rows = [...app.querySelectorAll("table.consumers tbody tr")].map((tr) => [...tr.children].map((td) => td.textContent));
    expect(rows).toEqual([["ai-native-ref", "Shadow", "Refused", "MissingParameter"], ["cloud-native-ref", "Shadow", "Accepted", ""]]);
    expect(app.querySelector('table.consumers .state-pill[data-tone="bad"]')?.textContent).toBe("Refused");
    expect(app.querySelector('table.consumers .state-pill[data-tone="ok"]')?.textContent).toBe("Accepted");
    expect(app.querySelectorAll("table.consumers .mode-badge")).toHaveLength(2);
    expect(app.textContent).not.toContain("Generation 4");
  });

  it("renders checkedByLine when meaning.text does not already include Meaning checked by, or wayOut alone when omitted", async () => {
    const partial = structuredClone(deadLinks);
    partial.meaning.text = "**Would merge without you when** an agent changes only link targets in Markdown.";
    const app1 = document.createElement("div");
    await mountSettings(app1, "/settings/merge-policies/policies/dead-links", fakeFetch({ "/api/policy/policies/dead-links": partial }));
    expect(app1.querySelector(".policy-meaning")?.textContent).toBe("Meaning checked by: the links-only shape: every changed line is a link target on the same host.");

    const withWayOut = structuredClone(deadLinks) as typeof deadLinks & { meaning: typeof deadLinks.meaning & { wayOut?: string } };
    withWayOut.meaning.wayOut = "To tighten this policy, add a holdout check.";
    const app2 = document.createElement("div");
    await mountSettings(app2, "/settings/merge-policies/policies/dead-links", fakeFetch({ "/api/policy/policies/dead-links": withWayOut }));
    expect(app2.querySelector(".policy-meaning")?.textContent).toBe("To tighten this policy, add a holdout check.");
  });

  it("leaves out a Why column no repository fills (gcp-0, 2026-11-25)", async () => {
    const quiet = structuredClone(deadLinks);
    quiet.status.consumers = quiet.status.consumers.map((c) => ({ ...c, accepted: true, reason: undefined }));
    const app = document.createElement("div");
    await mountSettings(app, "/settings/merge-policies/policies/dead-links", fakeFetch({ "/api/policy/policies/dead-links": quiet }));
    expect([...app.querySelectorAll("table.consumers thead th")].map((th) => th.textContent)).toEqual(["Repository", "Mode", "Status"]);
    expect([...app.querySelectorAll("table.consumers tbody tr")][0].children).toHaveLength(3);
  });

  it("offers a shipped preset with YAML, essentials open and valid optional fields folded", async () => {
    const app = document.createElement("div");
    await mountSettings(app, "/settings/merge-policies/policies/dead-links", fakeFetch({ "/api/policy/policies/dead-links": deadLinks, "/api/policy/policies": { policies: [deadLinks] } }));
    expect(app.querySelector(".policy-presets")?.textContent).toContain("Start from a shipped policy");
    expect(app.querySelector(".preset-yaml summary")?.textContent).toBe("Show the YAML");
    expect(app.querySelector('[data-key="allowedFiles"]')?.closest("details")).toBeNull();
    expect(app.querySelector('[data-key="maxModifiedLines"]')?.closest("details")?.querySelector("summary")?.textContent).toBe("Expert");
    expect(app.querySelector('[data-key="evidence"]')?.closest("details")?.querySelector("summary")?.textContent).toBe("Expert");
    expect(app.querySelector('[data-key="companionFiles"]')).toBeNull();
    expect(app.querySelector('[data-key="harness"]')).toBeNull();
  });

  it("opens the guide on its heading, closes it back to its button, and ends in the editor's first field", async () => {
    const app = document.createElement("div");
    document.body.replaceChildren(app);
    await mountSettings(app, "/settings/merge-policies/policies/dead-links", fakeFetch({ "/api/policy/policies/dead-links": deadLinks, "/api/policy/policies": { policies: [deadLinks] } }));
    const press = (text: string) => [...app.querySelectorAll("button")].find((b) => b.textContent === text)!.click();
    press("Guide me: what kind of change?");
    expect(document.activeElement).toBe(app.querySelector(".policy-guide h3"));
    press("Close");
    expect(app.querySelector(".policy-guide")).toBeNull();
    expect(document.activeElement?.textContent).toBe("Guide me: what kind of change?");
    press("Guide me: what kind of change?");
    press("Dead links a scan finds");
    press("Next: where, and how much");
    press("Open in the editor");
    expect(app.querySelector(".policy-guide")).toBeNull();
    expect(document.activeElement).toBe(app.querySelector(".policy-fields input, .policy-fields textarea"));
  });

  it("asks before a starting point replaces edited fields, and not before", async () => {
    const app = document.createElement("div");
    document.body.replaceChildren(app);
    await mountSettings(app, "/settings/merge-policies/policies/dead-links", fakeFetch({ "/api/policy/policies/dead-links": deadLinks, "/api/policy/policies": { policies: [deadLinks] } }));
    const use = () => [...app.querySelectorAll<HTMLButtonElement>(".policy-presets button")].find((b) => b.textContent === "Use dead-links")!;
    const lines = () => app.querySelector<HTMLInputElement>('input[data-field="maxModifiedLines"]')!;
    const saved = lines().value;
    use().click();
    expect(app.querySelector(".confirm-box")).toBeNull(); // nothing typed: nothing to lose
    lines().value = "99";
    lines().dispatchEvent(new Event("input"));
    use().click();
    expect(app.querySelector(".confirm-box strong")?.textContent).toBe("Replace your changes?");
    app.querySelector<HTMLButtonElement>('[data-act="confirm-box-cancel"]')!.click();
    expect(lines().value).toBe("99");
    use().click();
    app.querySelector<HTMLButtonElement>('[data-act="confirm-box-confirm"]')!.click();
    await vi.waitFor(() => expect(lines().value).toBe(saved));
    app.remove(); // its unsaved-changes guard goes with it
  });

  it("previews an edit: the manifest to submit, and each repository's change, live first", async () => {
    const calls: string[] = [];
    const app = document.createElement("div");
    await mountSettings(app, "/settings/merge-policies/policies/dead-links", fakeFetch({ "/api/policy/policies/dead-links": deadLinks,
      "/api/policy/policies/dead-links/preview": { valid: true, manifestPath: "mergepolicy-dead-links.yaml", manifest: deadLinks.manifest, consumers: [
        { repository: "ai-native-ref", mode: "shadow", change: "relaxation", resolves: true },
        { repository: "cloud-native-ref", mode: "live", change: "relaxation", why: ["maxModifiedLines 20 -> 40"], resolves: true }] } }, calls));
    const input = app.querySelector<HTMLInputElement>('input[data-field="maxModifiedLines"]')!;
    expect(input.getAttribute("aria-label")).toBeNull();
    expect(input.name).toBe("maxModifiedLines");
    expect(input.autocomplete).toBe("off");
    expect(app.querySelector(".policy-preview")?.getAttribute("role")).toBe("status");
    expect(app.querySelector(".policy-preview")?.getAttribute("aria-live")).toBe("polite");
    input.value = "40";
    input.dispatchEvent(new Event("input"));
    app.querySelector<HTMLButtonElement>(".policy-editor button.primary")!.click();
    await new Promise((r) => setTimeout(r, 0));
    expect(calls.at(-1)).toContain(`POST /api/policy/policies/dead-links/preview`);
    expect(calls.at(-1)).toContain(`"maxModifiedLines":40`);
    expect(app.textContent).toContain("Copy mergepolicy-dead-links.yaml");
    const impact = [...app.querySelectorAll("table.impact tbody tr")].map((tr) => [...tr.children].map((td) => td.textContent));
    expect(impact[0]).toEqual(["cloud-native-ref", "LIVE", "relaxation", "maxModifiedLines 20 -> 40"]);
    expect(impact[1][0]).toBe("ai-native-ref");
  });

  it("says why a repository that resolves is held, and in which mode it is served", async () => {
    const app = document.createElement("div");
    await mountSettings(app, "/settings/merge-policies/policies/dead-links", fakeFetch({ "/api/policy/policies/dead-links": deadLinks,
      "/api/policy/policies/dead-links/preview": { valid: true, manifest: deadLinks.manifest, consumers: [
        { repository: "cloud-native-ref", mode: "live", change: "tightening", resolves: true, servedMode: "shadow", reason: "Unchecked: nothing checks it" }] } }, []));
    app.querySelector<HTMLButtonElement>(".policy-editor button.primary")!.click();
    await new Promise((r) => setTimeout(r, 0));
    const row = [...app.querySelectorAll("table.impact tbody tr td")].map((td) => td.textContent);
    expect(row[2]).toBe("tightening, served in shadow: Unchecked: nothing checks it");
  });

  it("says an edit the factory refuses, and offers nothing to copy", async () => {
    const app = document.createElement("div");
    await mountSettings(app, "/settings/merge-policies/policies/dead-links", fakeFetch({ "/api/policy/policies/dead-links": deadLinks,
      "/api/policy/policies/dead-links/preview": { valid: false, errors: ["class dead-links: mode is the binding's"] } }));
    app.querySelector<HTMLButtonElement>(".policy-editor button.primary")!.click();
    await new Promise((r) => setTimeout(r, 0));
    expect(app.textContent).toContain("class dead-links: mode is the binding's");
    expect(app.textContent).not.toContain("Copy mergepolicy-dead-links.yaml");
  });

  it("backtests the edited policy against the selected repository", async () => {
    const calls: string[] = [];
    const app = document.createElement("div");
    await mountSettings(app, "/settings/merge-policies/policies/dead-links", fakeFetch({
      "/api/policy/policies/dead-links": deadLinks,
      "/api/policy/repositories": { repositories: ["Smana/ai-native-ref"] },
      "/api/policy/repositories/Smana/ai-native-ref/backtest": { valid: true, repository: "Smana/ai-native-ref", since: "2026-11-01",
        counts: { considered: 1, changed: 1, unchanged: 0, unknown: 0, matched: 0 },
        rows: [{ pullRequest: 42, url: "https://github.com/Smana/ai-native-ref/pull/42", policy: "dead-links",
          before: { verdict: "shadow", reason: "shadow_would_arm" }, after: { verdict: "human", reason: "patch_too_large" }, change: "changed" }] },
    }, calls));
    const input = app.querySelector<HTMLInputElement>('input[data-field="maxModifiedLines"]')!;
    input.value = "10";
    input.dispatchEvent(new Event("input"));
    [...app.querySelectorAll("button")].find((b) => b.textContent === "Backtest the last 30 days")!.click();
    await new Promise((r) => setTimeout(r, 0));
    expect(calls.at(-1)).toContain('POST /api/policy/repositories/Smana/ai-native-ref/backtest {"kind":"policy","policy":"dead-links"');
    expect(calls.at(-1)).toContain('"maxModifiedLines":10');
    expect(app.querySelector(".backtest-table a")?.getAttribute("href")).toBe("https://github.com/Smana/ai-native-ref/pull/42");
  });

  it("lists the policies by what they allow on the merge policies page", async () => {
    const app = document.createElement("div");
    await mountSettings(app, "/settings/merge-policies", fakeFetch({ "/api/policy/repositories": { repositories: [] }, "/api/policy/policies": { policies: [deadLinks] } }));
    const rows = [...app.querySelectorAll("table.policy-table tbody tr")].map((tr) => [...tr.children].map((td) => td.textContent));
    expect(rows).toEqual([["dead-links", "an agent changes only link targets in Markdown, at most 20 lines", "2 repositories"]]);
    expect(app.querySelector('table.policy-table a[href="/policies/policies/dead-links"]')).not.toBeNull();
  });

  // Correctness signals W2, W4: a policy with only requires, evidence and monitor opens with its
  // sentence, those fields in plain words, and each binding read-only: no empty form.
  it("explains a policy whose fields the form does not edit (alert-rules)", async () => {
    const alertRules = {
      name: "alert-rules", generation: 2, manifestPath: "mergepolicy-alert-rules.yaml", manifest: "kind: MergePolicy\n",
      spec: { description: "Alert rule changes.", requires: ["plan"], evidence: "standard", monitor: { verification: { within: "2h0m0s" }, followUpWindow: "2h0m0s" } },
      status: { observedGeneration: 2, consumerCount: 1, currentCount: 1, consumers: [{ repository: "cloud-native-ref", mode: "shadow", servedGeneration: 2, accepted: true }] },
      meaning: { signal: "none", prose: false, lead: "Would merge without you when", when: "an agent changes files and a reviewer approves", checkedBy: "nothing",
        notChecked: "what a change means", wayOut: "To have its meaning checked, require a plan and tests.",
        text: "**Would merge without you when** an agent changes files and a reviewer approves. **Meaning checked by** nothing. **Not checked:** what a change means. **To have its meaning checked,** require a plan and tests." },
      bindings: [{ repository: "Smana/cloud-native-ref", mode: "shadow", holdoutChecks: ["rules"],
        meaning: { signal: "none", prose: false, lead: "", checkedBy: "nothing", when: "an agent changes YAML under `observability/` and a reviewer approves", text: "x" } }],
    };
    const app = document.createElement("div");
    await mountSettings(app, "/settings/merge-policies/policies/alert-rules", fakeFetch({ "/api/policy/policies/alert-rules": alertRules }));
    expect(app.querySelector(".policy-sentence")!.textContent).toContain("Meaning checked by nothing");
    expect(app.querySelector(".policy-meaning")).toBeNull();
    const fixed = Object.fromEntries([...app.querySelectorAll(".policy-readonly li")].map((li) => [(li as HTMLElement).dataset.key, li.querySelector(".readonly-words")!.textContent]));
    expect(fixed).toEqual({
      requires: "Tasks that touch these files run: a plan you approve",
      evidence: "20 agreed decisions before promotion",
      monitor: "After a merge, waits 2 h for RunLore's verdict and reads follow-up fixes for 2 h.",
    });
    // Bindings and consumers merge into a single unified table with clickable repo links.
    expect(app.querySelectorAll("table.consumers")).toHaveLength(1);
    const rows = [...app.querySelectorAll("table.consumers tbody tr")].map((tr) => [...tr.children].map((td) => td.textContent));
    expect(rows).toEqual([["Smana/cloud-native-ref", "Shadow", "Accepted", "an agent changes YAML under observability/ and a reviewer approves", "rules"]]);
    expect(app.querySelector("table.consumers a")!.getAttribute("href")).toBe("/policies/Smana/cloud-native-ref");
    expect(app.textContent).not.toContain("Each binding must supply");
    expect(app.textContent).not.toContain("No extra policy restriction");
  });

  it("guards against accidental navigation when the policy editor has unsaved edits", async () => {
    const app = document.createElement("div");
    document.body.append(app);
    try {
      await mountSettings(app, "/settings/merge-policies/policies/dead-links", fakeFetch({ "/api/policy/policies/dead-links": deadLinks }));
      const cleanEv = new Event("beforeunload", { cancelable: true });
      window.dispatchEvent(cleanEv);
      expect(cleanEv.defaultPrevented).toBe(false);

      const input = app.querySelector<HTMLInputElement>('input[data-field="maxModifiedLines"]')!;
      input.value = "42";
      input.dispatchEvent(new Event("input"));

      const dirtyEv = new Event("beforeunload", { cancelable: true });
      window.dispatchEvent(dirtyEv);
      expect(dirtyEv.defaultPrevented).toBe(true);
    } finally { app.remove(); }
  });

  it("says when the factory sends no sentence, and does not build one", async () => {
    const old = structuredClone(deadLinks) as Partial<typeof deadLinks>;
    delete old.meaning;
    const app = document.createElement("div");
    await mountSettings(app, "/settings/merge-policies/policies/dead-links", fakeFetch({ "/api/policy/policies/dead-links": old }));
    expect(app.querySelector(".policy-sentence")!.textContent).toBe("This factory does not say what checks this policy's meaning. Update Maku to see it.");
    expect(app.querySelector(".policy-meaning")).toBeNull();
  });

  // W3: every rendered field has its help line, naming what happens when it is exceeded or unmet.
  it("puts a help line under every field of the form", async () => {
    const app = document.createElement("div");
    await mountSettings(app, "/settings/merge-policies/policies/dead-links", fakeFetch({ "/api/policy/policies/dead-links": deadLinks }));
    const fields = [...app.querySelectorAll<HTMLElement>("label.editor-field")];
    expect(fields.length).toBeGreaterThan(8);
    for (const f of fields) expect(f.querySelector(".field-help")?.textContent, f.dataset.key).toMatch(/\S/);
    expect(app.querySelector('[data-key="maxModifiedLines"] .field-help')!.textContent).toContain("patch_too_large");
  });

  it("renders a loading skeleton immediately and fetches policy, catalog, and repositories in parallel", async () => {
    let resolvePolicy!: (r: Response) => void;
    const seen: string[] = [];
    const get = (async (input: RequestInfo | URL) => {
      const path = String(input);
      seen.push(path);
      if (path === "/api/policy/policies/dead-links") {
        return new Promise<Response>((res) => { resolvePolicy = res; });
      }
      if (path === "/api/policy/policies") return new Response(JSON.stringify({ policies: [deadLinks] }), { status: 200 });
      if (path === "/api/policy/repositories") return new Response(JSON.stringify({ repositories: ["Smana/cloud-native-ref"] }), { status: 200 });
      return new Response(JSON.stringify({ error: "not_found" }), { status: 404 });
    }) as typeof fetch;
    const app = document.createElement("div");
    const done = mountSettings(app, "/policies/policies/dead-links", get);
    expect(app.querySelector("main .skeleton")).not.toBeNull();
    expect(seen).toContain("/api/policy/policies/dead-links");
    expect(seen).toContain("/api/policy/policies");
    expect(seen).toContain("/api/policy/repositories");
    resolvePolicy(new Response(JSON.stringify(deadLinks), { status: 200 }));
    await done;
    expect(app.querySelector("main .skeleton")).toBeNull();
    expect(app.querySelector(".policy-sentence")).not.toBeNull();
  });
});
