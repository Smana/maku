// SPDX-License-Identifier: Apache-2.0

import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { differences, mountRoutineCatalog, type RoutineCatalogResponse } from "../src/routine-catalog";
import { ROUTINE_DEFAULTS } from "../src/routine-defaults";
import { mountRoutines } from "../src/routines";

function catalogFixture(over: Partial<RoutineCatalogResponse> = {}): RoutineCatalogResponse {
  return {
    uiWrite: false,
    upkeepDailyUSD: 20.0,
    repositories: ["Smana/ai-native-ref", "Smana/cloud-native-ref", "Smana/empty-repo"],
    capabilities: [
      {
        repository: "Smana/ai-native-ref",
        canWrite: false,
        egress: ["pypi"],
        boundRoutines: [],
      },
      {
        repository: "Smana/cloud-native-ref",
        canWrite: true,
        egress: ["golang", "npm"],
        boundRoutines: ["dead-links"],
      },
      {
        repository: "Smana/empty-repo",
        canWrite: true,
        egress: [],
        boundRoutines: [],
      },
    ],
    routines: [
      {
        name: "dead-links",
        description: "Fix dead external links in docs",
        catalog: true,
        workflow: "quick",
        dataClass: "public",
        defaultPrompt: "## Goal\nFix dead links.\n\n## Verify\n- Run link check\n",
        probeKind: "dead-links",
        requires: ["oracleClass"],
        maxOpenPRs: 1,
        maxCostUSD: 2.0,
        cooldown: "24h0m0s",
        breaker: {
          window: 10,
          minSamples: 5,
          minMergeRate: 0.25,
          maxConsecutiveClosed: 3,
          maxConsecutiveFailures: 3,
        },
        egress: ["npm"],
        consumerCount: 1,
        consumers: [{ repository: "Smana/cloud-native-ref", mode: "propose", paused: false }],
      },
      {
        name: "renovate-red",
        description: "Investigate failing dependency update PRs",
        catalog: true,
        workflow: "standard",
        dataClass: "internal",
        defaultPrompt: "## Goal\nFix red Renovate PR.\n\n## Verify\n- Tests pass\n",
        probeKind: "renovate-red",
        maxOpenPRs: 2,
        maxCostUSD: 3.5,
        breaker: {
          window: 10,
          minSamples: 5,
          minMergeRate: 0.25,
          maxConsecutiveClosed: 3,
          maxConsecutiveFailures: 3,
        },
        probeAuthor: "renovate[bot]",
        consumerCount: 0,
        consumers: [],
      },
      {
        name: "custom-audit",
        description: "Platform custom audit",
        catalog: false,
        workflow: "quick",
        probeKind: "actions-findings",
        requires: ["probeWorkflow"],
        maxOpenPRs: 1,
        maxCostUSD: 1.5,
        breaker: {
          window: 8,
          minSamples: 4,
          minMergeRate: 0.5,
          maxConsecutiveClosed: 2,
          maxConsecutiveFailures: 2,
        },
        consumerCount: 0,
        consumers: [],
      },
    ],
    ...over,
  };
}

function fakeFetch(routes: Record<string, Response | unknown>, calls: { path: string; credentials?: RequestCredentials }[] = []): typeof fetch {
  return (async (input: RequestInfo | URL, init?: RequestInit) => {
    const path = String(input);
    calls.push({ path, credentials: init?.credentials });
    if (!(path in routes)) {
      return new Response(JSON.stringify({ error: "not_found" }), { status: 404 });
    }
    const v = routes[path];
    if (v instanceof Response) return v.clone();
    return new Response(JSON.stringify(v), { status: 200 });
  }) as typeof fetch;
}

describe("routine catalog (/routines/catalog)", () => {
  const rows = (app: ParentNode) => [...app.querySelectorAll<HTMLElement>("li.routine-catalog-row")];
  const words = (e: Element) => [...e.children].filter((c) => c.localName !== "details").map((c) => c.textContent).join(" ");

  it("lists name, what it does, what it needs, the cost limit and Enable; the rest folds in place", async () => {
    const calls: { path: string; credentials?: RequestCredentials }[] = [];
    const app = document.createElement("div");
    await mountRoutines(app, "/routines/catalog", fakeFetch({ "/api/routines/catalog": catalogFixture() }, calls));
    expect(calls.some((c) => c.path === "/api/routines/catalog" && c.credentials === "same-origin")).toBe(true);
    expect(app.querySelector('nav.section-nav a[aria-current="page"]')?.getAttribute("href")).toBe("/routines/catalog");
    const [links, renovate, audit] = rows(app);
    expect(words(links)).toMatch(/^dead-linksFix dead external links in docs NeedsMerge policyCost limit per run\$2\.00/);
    expect(words(renovate)).toContain("NeedsNothingCost limit per run$3.50");
    expect(words(audit)).toContain("Written for this install");
    expect(words(audit)).toContain("NeedsCI workflow");
    const fold = links.querySelector("details")!;
    expect(fold.open).toBe(false);
    expect(fold.querySelector("summary")?.getAttribute("aria-label")).toBe("Details of dead-links");
    expect(fold.textContent).toContain("Fix dead links.");
    expect(fold.textContent).toContain("Already onSmana/cloud-native-ref (Propose)");
    expect(app.textContent).toContain("All routines together may spend $20.00 a day.");
    expect(app.textContent).not.toMatch(/oracleClass|class\b.*policy|24h0m0s/);
  });

  it("shows in the details only what differs from the defaults", () => {
    const [links, renovate, audit] = catalogFixture().routines;
    expect(differences({ ...links, workflow: undefined, dataClass: undefined, cooldown: undefined, egress: [], maxFindings: 1, probeArtifact: "findings", probeFile: "findings.json" })).toEqual([]);
    expect(differences(links)).toContainEqual(["Wait after a closed pull request", "1 d"]);
    expect(differences(renovate)).toContainEqual(["Open pull requests at once", "2"]);
    expect(differences(audit)).toEqual([
      ["Workflow", "quick"], ["Pauses when fewer merge than", "50%"], ["Counted over", "the last 8 pull requests, from 4 on"],
      ["Pauses after closed in a row", "2"], ["Pauses after failed in a row", "2"]]);
  });

  it("holds the factory's own defaults", () => {
    const go = readFileSync(join(__dirname, "../../internal/factory/config/routines.go"), "utf8");
    const of = (name: string) => JSON.parse(go.match(new RegExp(`\\b${name}\\s*= (.+)`))![1]) as unknown;
    const d = ROUTINE_DEFAULTS;
    expect([d.maxCostUSD, d.probeArtifact, d.probeFile, d.breaker.window, d.breaker.minSamples, d.breaker.minMergeRate, d.breaker.maxConsecutiveClosed, d.breaker.maxConsecutiveFailures]).toEqual(
      ["RoutineMaxCostUSD", "ProbeArtifact", "ProbeFile", "BreakerWindow", "BreakerMinSamples", "BreakerMinMergeRate", "BreakerMaxConsecutiveClosed", "BreakerMaxConsecutiveFailures"].map((n) => of(`Default${n}`)));
    expect(go).toContain("cmp.Or(b.MaxFindings, rt.Probe.MaxFindings, 1)");
    expect(go).toContain("cmp.Or(b.MaxOpenPRs, rt.MaxOpenPRs, 1)");
  });

  it("offers Enable, Configure or View by the repository picked, and keeps an open fold", async () => {
    const app = document.createElement("div");
    await mountRoutineCatalog(app, fakeFetch({ "/api/routines/catalog": catalogFixture() }));
    const select = app.querySelector<HTMLSelectElement>('select[name="targetRepository"]')!;
    expect([...select.options].map((o) => o.value)).toEqual(["Smana/ai-native-ref", "Smana/cloud-native-ref", "Smana/empty-repo"]);
    const acts = () => [...app.querySelectorAll<HTMLAnchorElement>('a[data-act="enable"]')];
    expect(acts().map((a) => a.textContent)).toEqual(["View", "View", "View"]);
    expect(app.querySelector(".routine-catalog-repo-status")?.textContent).toContain("You can look, not enable, here");
    const fold = rows(app)[0].querySelector("details")!;
    fold.open = true;
    select.value = "Smana/cloud-native-ref";
    select.dispatchEvent(new Event("change"));
    expect(acts().map((a) => a.textContent)).toEqual(["Configure", "Enable", "Enable"]);
    expect(acts()[0].getAttribute("href")).toBe("/routines/Smana/cloud-native-ref/dead-links/edit?from=catalog");
    expect(acts()[1].getAttribute("aria-label")).toBe("Enable renovate-red on Smana/cloud-native-ref");
    expect(rows(app)[0].querySelector(".state-pill")?.textContent).toBe("On");
    expect(app.querySelector(".routine-catalog-repo-status")?.textContent).toContain("a YAML change to commit");
    expect(rows(app)[0].querySelector("details")).toBe(fold);
    expect(fold.open).toBe(true);

    const search = app.querySelector<HTMLInputElement>('input[name="catalogSearch"]')!;
    search.value = "renovate";
    search.dispatchEvent(new Event("input"));
    expect(rows(app).filter((c) => !c.hidden).map((c) => c.dataset.routine)).toEqual(["renovate-red"]);
    search.value = "";
    search.dispatchEvent(new Event("input"));
    expect(rows(app).filter((c) => !c.hidden)).toHaveLength(3);
  });

  it("neutralizes untrusted HTML/script payloads via textContent (zero innerHTML)", async () => {
    const xss = catalogFixture({
      repositories: ['<img src=x onerror="alert(1)">/repo'],
      capabilities: [
        {
          repository: '<img src=x onerror="alert(1)">/repo',
          canWrite: true,
          boundRoutines: [],
        },
      ],
      routines: [
        {
          name: "dead-links",
          description: '<script>alert("desc")</script>',
          catalog: true,
          workflow: "quick",
          defaultPrompt: '<img src=x onerror="alert(2)">',
          probeKind: "actions-findings",
          requires: ['<svg onload="alert(3)">'],
          maxOpenPRs: 1,
          maxCostUSD: 2.0,
          breaker: { window: 10, minSamples: 5, minMergeRate: 0.25, maxConsecutiveClosed: 3, maxConsecutiveFailures: 3 },
          probeWorkflow: '<img src=x onerror="alert(4)">',
          consumerCount: 1,
          consumers: [{ repository: '<img src=x onerror="alert(5)">/repo', mode: "propose", paused: false }],
        },
      ],
    });

    const app = document.createElement("div");
    await mountRoutineCatalog(app, fakeFetch({ "/api/routines/catalog": xss }));

    expect(app.querySelector("main")!.querySelectorAll("img, script, svg")).toHaveLength(0);
    expect(app.textContent).toContain('<script>alert("desc")</script>');
    expect(app.textContent).toContain('<img src=x onerror="alert(2)">');
    expect(app.textContent).toContain('<svg onload="alert(3)">');
  });

  it("handles empty repositories and server errors cleanly", async () => {
    const emptyApp = document.createElement("div");
    await mountRoutineCatalog(
      emptyApp,
      fakeFetch({
        "/api/routines/catalog": catalogFixture({ repositories: [], capabilities: [] }),
      }),
    );
    expect(emptyApp.textContent).toContain("No readable repositories");
    expect(emptyApp.querySelectorAll('a[data-act="enable"]')).toHaveLength(0);

    const errApp = document.createElement("div");
    await mountRoutineCatalog(
      errApp,
      fakeFetch({
        "/api/routines/catalog": new Response(JSON.stringify({ error: "routine_state_unavailable" }), { status: 503 }),
      }),
    );
    expect(errApp.textContent).toContain("Routine state store is unavailable");
  });

  it("shows an issues routine's author and title prefix", async () => {
    const app = document.createElement("div");
    const kbGaps = {
      name: "kb-gaps",
      description: "Draft one knowledge-base entry per gap",
      catalog: true,
      workflow: "standard",
      probeKind: "issues",
      maxFindings: 1,
      probeAuthor: "runlore[bot]",
      probeTitlePrefix: "knowledge-gap: ",
      maxOpenPRs: 1,
      maxCostUSD: 2,
      breaker: { window: 10, minSamples: 5, minMergeRate: 0.25, maxConsecutiveClosed: 3, maxConsecutiveFailures: 3 },
      consumerCount: 0,
      consumers: [],
    };
    await mountRoutineCatalog(app, fakeFetch({ "/api/routines/catalog": catalogFixture({ routines: [kbGaps] }) }));
    const card = rows(app)[0];
    expect(card.textContent).toContain("Looks atopen issues");
    expect(card.textContent).toContain("Issue authorrunlore[bot]");
    expect(card.textContent).toContain("Issue title starts withknowledge-gap:");
    expect(card.textContent).not.toContain("Pull request author");
  });
});
