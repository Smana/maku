// SPDX-License-Identifier: Apache-2.0

import { readFileSync } from "node:fs";
import { join } from "node:path";
import { afterEach, describe, expect, it, vi } from "vitest";
import { canonicalPath, evidenceAge, blockerActions, hardeningLine, explain, isSettings, LADDER_LEGEND, modeCounts, mountSettings, poll, settingsFrame, trackRecord, type Evidence, type Rate, type RepositoryPage } from "../src/settings";
import { READING } from "../src/class-card";

const ev = (over: Partial<Evidence> = {}): Evidence => ({
  shadow: { mergedUnchanged: 20, changed: 1, reverted: 0, autoMerged: 0, drill: 1, reviewers: [{ model: "glm-5.3", mergedUnchanged: 20, changed: 1 }] },
  clean: 20, bad: 0, immature: 2, pending: 1, bound: 0.139108, budget: 0.1, widen: false,
  ladder: [{ merges: 29, maxBad: 0, reached: false }, { merges: 46, maxBad: 1, reached: false }, { merges: 61, maxBad: 2, reached: false }],
  drill: "passed", minimum: 20, eligible: true, ...over,
});

// page is cloud-native-ref bound to its Repository under central authority: its bindings editor
// below the cards.
const page = (over: Partial<RepositoryPage> = {}): RepositoryPage => ({
  report: { repository: "Smana/cloud-native-ref", minimum: 20, readAt: "2026-11-08T00:00:00Z", evidenceAt: "2026-11-08T00:00:00Z", factory: "aws-0", defaultBranch: "main",
    harnessProfiles: ["docs-standard"], guardrails: { maxPatchFiles: 20 }, file: "factory: aws-0\n", policy: { factory: "aws-0" },
    repositoryObject: "cloud-native-ref", repositoryManifest: "kind: Repository\n", repositoryManifestPath: "repository-cloud-native-ref.yaml",
    repositoryStatus: { namespace: "agent-system", generation: 3, status: { observedGeneration: 3, authority: "central" } },
    bindings: [{ name: "docs-links", mode: "shadow", policyGeneration: 1, parameters: { name: "docs-links", mode: "shadow" }, accepted: true },
      { name: "revert", mode: "live", policyGeneration: 1, parameters: { name: "revert", mode: "live" }, accepted: true }],
    classes: [
    { class: "docs-links", source: "central", mode: "shadow", evidence: ev(),
      proposal: { path: ".github/maku.yaml", line: 6, file: "factory: aws-0\n", editURL: "https://github.com/Smana/cloud-native-ref/edit/main/.github/maku.yaml" } },
    { class: "revert", source: "central", mode: "live", evidence: ev({ eligible: false, clean: 3, blockers: ["below_minimum"] }), unproposed: "not_shadow" },
  ] },
  promotions: [], exceptions: [], you: { login: "Smana", maintainer: true, operator: false }, ...over,
});

// notMigrated is page() with no Repository: the factory's config file serves its classes.
const notMigrated = (): RepositoryPage => {
  const p = page();
  for (const k of ["repositoryObject", "repositoryManifest", "repositoryManifestPath", "repositoryStatus", "bindings"] as const) delete p.report[k];
  return p;
};

// fakeFetch answers by path (falling back to the queryless path) and records each call.
function fakeFetch(routes: Record<string, unknown>, calls: string[] = []): typeof fetch {
  return (async (input: RequestInfo | URL, init?: RequestInit) => {
    const path = String(input);
    calls.push(`${init?.method ?? "GET"} ${path}${init?.body ? " " + String(init.body) : ""}`);
    const basePath = path.split("?")[0];
    const key = path in routes ? path : basePath in routes ? basePath : undefined;
    if (key === undefined) return new Response(JSON.stringify({ error: "not_found" }), { status: 404 });
    const v = routes[key];
    if (v instanceof Response) return v;
    return new Response(JSON.stringify(v), { status: 200 });
  }) as typeof fetch;
}

const settle = () => new Promise((r) => setTimeout(r, 0));

describe("settings and policy routes", () => {
  it("answers canonical /system and /policies paths plus legacy /settings aliases, and nothing else", () => {
    for (const p of [
      "/system", "/policies", "/policies/Smana/cloud-native-ref", "/policies/evidence",
      "/policies/Smana/cloud-native-ref/decisions/12", "/policies/policies/dead-links",
      "/settings", "/settings/merge-policies", "/settings/merge-policies/Smana/cloud-native-ref",
      "/settings/evidence", "/settings/merge-policies/Smana/cloud-native-ref/decisions/12",
      "/settings/merge-policies/policies/dead-links",
    ]) {
      expect(isSettings(p), p).toBe(true);
    }
    for (const p of [
      "/", "/r/abcdefgh", "/policies/approval-memory", "/settings/approval-memory",
      "/policies/Smana", "/settings/merge-policies/Smana", "/settings/x/y/z", "/policies/x/y/z",
    ]) {
      expect(isSettings(p), p).toBe(false);
    }
  });

  it("maps every legacy /settings path to its canonical /system or /policies route", () => {
    expect(canonicalPath("/settings")).toBe("/system");
    expect(canonicalPath("/settings/merge-policies")).toBe("/policies");
    expect(canonicalPath("/settings/merge-policies/Smana/maku")).toBe("/policies/Smana/maku");
    expect(canonicalPath("/settings/merge-policies/Smana/maku/decisions/12")).toBe("/policies/Smana/maku/decisions/12");
    expect(canonicalPath("/settings/merge-policies/policies/docs")).toBe("/policies/policies/docs");
    expect(canonicalPath("/settings/evidence")).toBe("/policies/evidence");
    expect(canonicalPath("/settings/approval-memory")).toBe("/policies/approval-memory");
    expect(canonicalPath("/system")).toBeNull();
    expect(canonicalPath("/policies")).toBeNull();
    expect(canonicalPath("/")).toBeNull();
  });
});

describe("evidence", () => {
  it("writes MP7's numbers as a track record in words, and blockers as actions", () => {
    expect(trackRecord(ev()).textContent).toBe("20 agreed (20 needed) · 0 wrong calls · 2 awaiting outcome · 1 awaiting a verdict · worst-case wrong-call rate ≤ 14 % · rollback drill done");
    expect(trackRecord(ev({ shadow: { ...ev().shadow, unknownVersion: 3 } })).textContent).toContain("0 wrong calls · 3 under an unknown version · ");
    expect(blockerActions(ev({ clean: 19, bad: 2, blockers: ["below_minimum", "bad_outcome", "no_drill"] })))
      .toEqual(["needs 1 more decision you agree with", "2 wrong calls to explain", "run a rollback drill (factory/drill)"]);
    expect(blockerActions(ev({ unread: [9], blockers: ["history_unread"] }))).toEqual(["edit the text of #9: it may hide a wrong call"]);
    expect(blockerActions(ev({ blockers: [] }))).toEqual([]);
  });
  it("shows the two rates apart, with no percentage under five decisions", () => {
    const rates = (agreement: Rate, outcome: Rate) => trackRecord(ev({ agreement, outcome })).textContent;
    expect(rates({ right: 9, wrong: 0, worst: 0.283 }, { right: 4, wrong: 1, worst: 0.657 }))
      .toBe("20 agreed (20 needed) · 0 wrong calls · 2 awaiting outcome · 1 awaiting a verdict · people's decisions: 9 of 9 agreed, at worst 28 % wrong · without a person: 4 of 5 quiet, at worst 66 % wrong · rollback drill done");
    expect(rates({ right: 1, wrong: 0 }, { right: 0, wrong: 0 })).toContain("people's decisions: too few to say (1 merge) · without a person: none yet");
    expect(rates({ right: 1, wrong: 0, worst: null as unknown as number }, { right: 0, wrong: 0 })).toContain("people's decisions: too few to say (1 merge)");
  });
  it("explains a refusal by its code, and names an unknown one", () => {
    expect(explain("not_eligible")).toMatch(/minimum/);
    expect(explain("brand_new")).toBe("Something this page does not know (brand_new)");
    expect(explain("HTTP 500")).toBe("The broker did not answer as expected (HTTP 500). Retry.");
    expect(explain("Failed to fetch")).toBe("Failed to fetch");
  });
  it.each<[string, RegExp]>([
    ["not_eligible", /minimum.*lines under the policy/],
    ["not_promotable", /neither in shadow nor a demoted one/],
    ["policy_moving", /within five minutes/],
    ["no_write_connection", /merge\.mergerLogin.*factory App/],
    ["promotion_open", /open promotion.*Merge or close it/],
    ["promotion_superseded", /maku policy explain.*promote again once none is open/],
    ["promotion_branch_exists", /Delete it, then promote again/],
    ["no_repository_object", /Serve the repository from a Repository/],
    ["requester_too_long", /64 characters.*shorter principal/],
    ["promotion_unavailable", /Retry later.*factory's logs/],
    ["evidence_pending", /still being read from GitHub.*then retry/],
  ])("says the promotion refusal %s in words, with its next step", (code, words) => {
    expect(explain(code)).toMatch(words);
    expect(explain(code)).not.toContain("Refused:");
  });
});

describe("the repository page", () => {
  it("offers a maintainer the promotion of an eligible shadow class, and shows the proposal it gets", async () => {
    const calls: string[] = [];
    const proposal = { path: ".github/maku.yaml", line: 6, file: "factory: aws-0\nclasses: {}\n", editURL: "https://github.com/Smana/cloud-native-ref/edit/main/.github/maku.yaml" };
    const get = fakeFetch({ "/api/policy/repositories/Smana/cloud-native-ref": page(), "/api/policy/promotions": { promotion: { id: "aaaaaaaa" }, proposal, command: "gh pr create --repo Smana/cloud-native-ref" } }, calls);
    const app = document.createElement("div");
    await mountSettings(app, "/settings/merge-policies/Smana/cloud-native-ref", get);
    expect(app.textContent).toContain("20 agreed (20 needed)");
    expect(app.textContent).toContain("glm-5.3 20/21");
    expect(app.textContent).toContain("Live. 0 merged. 0 quiet. 0 wrong calls.");
    expect(app.textContent).not.toContain("not shadow");
    const buttons = [...app.querySelectorAll("button")].filter((b) => b.textContent === "Promote to live");
    expect(buttons).toHaveLength(1);
    buttons[0].click();
    await settle();
    expect(calls).toContain(`POST /api/policy/promotions {"repository":"Smana/cloud-native-ref","class":"docs-links"}`);
    const pre = app.querySelector("pre.proposal-file");
    expect(pre?.textContent).toBe(proposal.file);
    const edit = [...app.querySelectorAll("a")].find((a) => a.textContent === "edit the file on GitHub ↗");
    expect(edit?.getAttribute("href")).toBe(proposal.editURL);
    expect(app.querySelector("pre.proposal-command")?.textContent).toBe("gh pr create --repo Smana/cloud-native-ref");
  });

  it("links the pull request the factory opened and offers no manual state buttons", async () => {
    const p = page();
    const url = "https://github.com/Smana/cloud-native-ref/pull/91";
    const app = document.createElement("div");
    await mountSettings(app, "/settings/merge-policies/Smana/cloud-native-ref", fakeFetch({
      "/api/policy/repositories/Smana/cloud-native-ref": p,
      "/api/policy/promotions": { promotion: { id: "aaaaaaaa", pullRequestURL: url }, proposal: p.report.classes[0].proposal },
    }));
    [...app.querySelectorAll("button")].find((b) => b.textContent === "Promote to live")!.click();
    await settle();
    const opened = [...app.querySelectorAll("a")].find((a) => a.textContent === "Open the promotion pull request ↗");
    expect(opened?.getAttribute("href")).toBe(url);
    expect(app.querySelector("pre.proposal-file")).toBeNull();
    expect([...app.querySelectorAll("button")].map((b) => b.textContent)).not.toContain("Merged");
    expect([...app.querySelectorAll("button")].map((b) => b.textContent)).not.toContain("Abandon");
  });

  it("links every Policies tab from its section nav, approval memory included", async () => {
    const app = document.createElement("div");
    await mountSettings(app, "/policies/Smana/cloud-native-ref",
      fakeFetch({ "/api/policy/repositories/Smana/cloud-native-ref": page() }));
    const primary = [...app.querySelectorAll("nav.primary-nav a")].map((a) => a.getAttribute("href"));
    expect(primary).toEqual(["/", "/projects", "/routines", "/policies", "/learning"]);
    expect(app.querySelector('nav.primary-nav a[aria-current="page"]')?.getAttribute("href")).toBe("/policies");
    expect(app.querySelector(".page-header a.system-link")?.getAttribute("href")).toBe("/system");
    const nav = [...app.querySelectorAll("nav.section-nav a")].map((a) => a.getAttribute("href"));
    expect(nav).toEqual(["/policies", "/policies/evidence", "/policies/approval-memory"]);
  });

  it("marks the page's section as the current tab, one tab at a time", async () => {
    const current = async (path: string) => {
      const app = document.createElement("div");
      await mountSettings(app, path, fakeFetch({
        "/api/policy/repositories/Smana/cloud-native-ref": page(),
        "/api/policy/repositories": { repositories: [] },
        "/api/install": { unsafe: [], version: "v0.59.0" },
      }));
      return [...app.querySelectorAll('nav.section-nav a[aria-current="page"]')].map((a) => a.textContent);
    };
    expect(await current("/system")).toEqual([]);
    expect(document.title).toBe("System \u00b7 Maku");
    expect(await current("/policies")).toEqual(["Repositories"]);
    expect(document.title).toBe("Policies \u00b7 Maku");
    expect(await current("/policies/Smana/cloud-native-ref")).toEqual(["Repositories"]);
    expect(document.title).toBe("Smana/cloud-native-ref \u00b7 Maku");
    expect(await current("/policies/evidence")).toEqual(["Evidence"]);
    expect(document.title).toBe("Evidence \u00b7 Maku");
  });

  it("frames approval memory, routines, and system with unified section nav rules", async () => {
    const app = document.createElement("div");
    const main = settingsFrame(app, "Approval memory", "/policies/approval-memory");
    expect(document.title).toBe("Approval memory \u00b7 Maku");
    expect(main.id).toBe("main");
    expect(document.body.querySelector("a.skip-link")?.getAttribute("href")).toBe("#main");
    expect(app.querySelector("header.page-header h1")?.textContent).toBe("Approval memory");
    expect(app.querySelector("nav.section-nav")?.getAttribute("aria-label")).toBe("Policies");
    expect(app.querySelector('nav.section-nav a[aria-current="page"]')?.getAttribute("href")).toBe("/policies/approval-memory");
    expect(main.parentElement).toBe(app);

    const noAM = document.createElement("div");
    settingsFrame(noAM, "Policies", "/policies", undefined, fakeFetch({
      "/api/install": { unsafe: [], capabilities: { routines: true, policies: true, approvalMemory: false, learning: false } },
    }));
    await settle();
    expect(noAM.querySelector<HTMLAnchorElement>('nav.section-nav a[href="/policies/approval-memory"]')?.hidden).toBe(true);

    const routinesApp = document.createElement("div");
    settingsFrame(routinesApp, "Routines", "/routines");
    expect(document.title).toBe("Routines \u00b7 Maku");
    expect(routinesApp.querySelector("nav.section-nav")?.getAttribute("aria-label")).toBe("Routines");
    expect([...routinesApp.querySelectorAll("nav.section-nav a")].map((a) => [a.textContent, a.getAttribute("href")])).toEqual([
      ["Active", "/routines"],
      ["Catalog", "/routines/catalog"],
    ]);
    expect(routinesApp.querySelector('nav.section-nav a[aria-current="page"]')?.getAttribute("href")).toBe("/routines");
    expect(routinesApp.querySelector('nav.primary-nav a[aria-current="page"]')?.getAttribute("href")).toBe("/routines");

    const systemApp = document.createElement("div");
    settingsFrame(systemApp, "System", "/system");
    expect(systemApp.querySelector("nav.section-nav")).toBeNull();
    expect(systemApp.querySelector('a.system-link[aria-current="page"]')?.getAttribute("href")).toBe("/system");
    expect(systemApp.querySelector('nav.primary-nav a[aria-current="page"]')).toBeNull();
  });

  it("renders breadcrumb, policy header, and Policies above Recent decisions on a repository page", async () => {
    const app = document.createElement("div");
    await mountSettings(app, "/policies/Smana/cloud-native-ref",
      fakeFetch({ "/api/policy/repositories/Smana/cloud-native-ref": page() }));
    const crumb = app.querySelector('nav.breadcrumb[aria-label="Breadcrumb"]');
    expect(crumb?.querySelector("a")?.getAttribute("href")).toBe("/policies");
    expect(crumb?.textContent).toContain("Smana/cloud-native-ref");
    const headings = [...app.querySelectorAll("main h2")].map((h) => h.textContent);
    expect(headings.indexOf("Policies")).toBeLessThan(headings.indexOf("Recent decisions"));
    const status = app.querySelector('main p.notice[role="status"]');
    expect(status?.getAttribute("aria-live")).toBe("polite");
    expect(app.querySelector<HTMLInputElement>('.timeline-form input[name="pr"]')).not.toBeNull();
  });

  it("offers a reader no button: the broker would refuse it", async () => {
    const app = document.createElement("div");
    await mountSettings(app, "/settings/merge-policies/Smana/cloud-native-ref",
      fakeFetch({ "/api/policy/repositories/Smana/cloud-native-ref": page({ you: { login: "dev", maintainer: false, operator: false } }) }));
    expect(app.querySelectorAll("button.primary:not([disabled])")).toHaveLength(0);
  });

  it("offers a maintainer an exception below the minimum, and an operator its decision", async () => {
    const short = page();
    short.report.classes[0].evidence = ev({ clean: 12, eligible: false, blockers: ["below_minimum"] });
    short.exceptions = [{ id: "cccccccc", repository: "Smana/cloud-native-ref", class: "docs-links", minimum: 10,
      justification: "a narrow class: ten clean decisions bound it", requestedBy: "Smana", requestedAt: "2026-11-08T00:00:00Z", state: "requested" }];
    short.you = { login: "ops", maintainer: true, operator: true };
    const calls: string[] = [];
    const app = document.createElement("div");
    await mountSettings(app, "/settings/merge-policies/Smana/cloud-native-ref",
      fakeFetch({ "/api/policy/repositories/Smana/cloud-native-ref": short, "/api/policy/exceptions/cccccccc": {} }, calls));
    expect(app.textContent).toContain("Needs 8 more decisions you agree with.");
    const card = app.querySelector("#class-docs-links")!;
    expect([...card.querySelectorAll("button")].some((b) => b.textContent === "Ask an operator for an exception")).toBe(true);
    const approve = [...card.querySelectorAll("button")].find((b) => b.textContent === "Approve")!;
    approve.click();
    expect(calls.some((c) => c.startsWith("POST"))).toBe(false); // it asks first
    expect(card.querySelector(".confirm-box")?.textContent).toContain("docs-links may go live on 10 agreed decisions instead of 20.");
    card.querySelector<HTMLButtonElement>('[data-act="confirm-box-confirm"]')!.click();
    await settle();
    expect(calls).toContain(`POST /api/policy/exceptions/cccccccc {"decision":"approved"}`);
  });

  it("says why a repository cannot be read, not a blank page", async () => {
    const app = document.createElement("div");
    await mountSettings(app, "/settings/merge-policies/Smana/secret", fakeFetch({}));
    expect(app.textContent).toContain("Not found, or not readable");
  });
});

describe("the system, index and evidence pages", () => {
  const two = () => fakeFetch({ "/api/policy/repositories": { repositories: ["Smana/cloud-native-ref", "Smana/broken"] },
    "/api/policy/repositories/Smana/cloud-native-ref": page(), "/api/approval-memory/grants": { grants: [{}, {}] } });

  it("renders Environment and Accounts (/link/github and /link/slack) on /system (and legacy /settings)", async () => {
    for (const path of ["/system", "/settings"]) {
      const app = document.createElement("div");
      await mountSettings(app, path, fakeFetch({
        "/api/install": {
          unsafe: [],
          version: "v0.58.0",
          environment: {
            broker: { version: "v0.58.0", namespace: "agent-system", authMode: "oidc" },
            factory: {
              reachable: true, version: "v0.58.0", name: "gcp-0", namespace: "agent-system",
              defaultHarness: "opencode", policyStage: "manage", hardening: "enforce", routinesUIWrite: true,
            },
          },
        },
      }));
      expect(app.querySelector("header.page-header h1")?.textContent).toBe("System");
      expect(app.querySelector("nav.section-nav")).toBeNull();
      const env = app.querySelector("section.settings-env")!;
      expect(env).not.toBeNull();
      expect(env.querySelector("h2")?.textContent).toBe("Environment");
      expect(env.querySelector('[data-tone="warn"]')).toBeNull();
      const pairs = [...env.querySelectorAll("dt")].map((dt) => [dt.textContent, dt.nextElementSibling?.textContent]);
      expect(pairs).toEqual([
        ["Broker version", "v0.58.0"],
        ["Factory version", "v0.58.0"],
        ["Factory", "gcp-0"],
        ["Namespace", "agent-system"],
        ["Sign-in mode", "OIDC"],
        ["Default harness", "opencode"],
        ["Merge policy stage", "manage"],
        ["Hardening", "enforce"],
        ["Routines UI write", "Enabled (ConfigMap)"],
        ["Install notices", "None"],
      ]);
      const accounts = app.querySelector("section.settings-accounts")!;
      expect(accounts.querySelector("h2")?.textContent).toBe("Accounts");
      const cards = [...accounts.querySelectorAll("a.settings-card")];
      expect(cards.map((a) => a.getAttribute("href"))).toEqual(["/link/github", "/link/slack"]);
      expect(cards.every((c) => c.querySelector('.settings-card-arrow[aria-hidden="true"]')?.textContent === "\u2192")).toBe(true);
      expect(app.querySelector("main ul")).toBeNull();
    }
  });

  it("flags version skew, unreachable factory, and skips the Environment panel on an older broker while keeping Accounts", async () => {
    const skewed = document.createElement("div");
    await mountSettings(skewed, "/system", fakeFetch({
      "/api/install": {
        unsafe: ["db_single_replica"],
        version: "v0.58.0",
        environment: {
          broker: { version: "v0.58.0", namespace: "rooms", authMode: "local" },
          factory: { reachable: true, version: "v0.57.0", name: "gcp-0", namespace: "factory", routinesUIWrite: false, demo: true },
        },
      },
    }));
    expect(skewed.querySelector('.settings-env [data-tone="warn"]')?.textContent).toBe("Version mismatch");
    expect(skewed.querySelector(".settings-env")?.textContent).toContain("v0.57.0 (differs from broker)");
    expect(skewed.querySelector(".settings-env")?.textContent).toContain("gcp-0 · demo");
    expect(skewed.querySelector(".settings-env")?.textContent).toContain("broker: rooms · factory: factory");
    expect(skewed.querySelector(".settings-env")?.textContent).toContain("Local (no sign-in)");
    expect(skewed.querySelector(".settings-env")?.textContent).toContain("Disabled (YAML export only)");
    expect(skewed.querySelector(".settings-env")?.textContent).toContain("1 notice: single-replica database");

    const unreachable = document.createElement("div");
    await mountSettings(unreachable, "/system", fakeFetch({
      "/api/install": {
        unsafe: [],
        version: "v0.58.0",
        environment: {
          broker: { version: "v0.58.0", authMode: "oidc" },
          factory: { reachable: false },
        },
      },
    }));
    expect(unreachable.querySelector(".settings-env")?.textContent).toContain("Unreachable");

    const legacy = document.createElement("div");
    await mountSettings(legacy, "/system", fakeFetch({
      "/api/install": { unsafe: [] },
    }));
    expect(legacy.querySelector("section.settings-env")).toBeNull();
    expect([...legacy.querySelectorAll("section.settings-accounts a")].map((a) => a.getAttribute("href"))).toEqual(["/link/github", "/link/slack"]);
  });

  it("says who is signed in, and whether GitHub is linked", async () => {
    const said = async (me: unknown) => {
      const app = document.createElement("div");
      await mountSettings(app, "/system", fakeFetch({ "/api/install": { unsafe: [] }, ...(me ? { "/api/me": me } : {}) }));
      return app.querySelector(".settings-accounts .signed-in")?.textContent;
    };
    const principal = "human:310275418225414";
    expect(await said({ principal, github: { state: "linked", login: "lea", linkedAt: "2025-11-13T12:00:00Z" } }))
      .toMatch(/^You are signed in as @lea\. Your GitHub account has been linked since 13 Nov 2025, \d\d:\d\d\.$/);
    expect(await said({ principal, github: { state: "none" } }))
      .toBe("You are signed in as 3102…human:310275418225414. Your GitHub account is not linked: Maku cannot tell what you may see or approve.");
    expect(await said({ principal: "human:lea", github: { state: "off" } })).toBe("You are signed in as lea.");
    expect(await said({ principal: "human:lea", github: { state: "unknown" } })).toBe("You are signed in as lea. Maku could not check your GitHub link just now.");
    expect(await said(new Response("no", { status: 503 }))).toBe("Maku could not check who you are signed in as.");
    expect(await said(undefined)).toBeUndefined(); // an older broker has no such route
  });

  it("lists each repository's decisions and closest policy to going live", async () => {
    const app = document.createElement("div");
    await mountSettings(app, "/policies", two());
    const rows = [...app.querySelectorAll("table.repo-table tbody tr")].map((tr) => [...tr.children].map((td) => td.textContent));
    expect(rows[0]).toEqual(["Smana/cloud-native-ref", "-", "-", "-", "-", "docs-links 20 (20 needed) Eligible"]);
    expect(app.querySelector('table.repo-table tbody tr .state-pill[data-tone="ok"]')?.textContent).toBe("Eligible");
    const ths = [...app.querySelectorAll<HTMLTableCellElement>("table.repo-table thead th")];
    expect(ths.map((th) => th.textContent)).toEqual(
      ["Repository", "Merged on its own", "Merged after approval", "Would have merged", "Waited (7 days)", "Closest to going live"]);
    expect(ths.every((th) => th.scope === "col")).toBe(true);
    expect(rows[1][0]).toBe("Smana/broken");
    expect(rows[1][1]).toMatch(/^Not readable: /);
    // One message across the row, never beside numbers it has nothing to do with.
    expect(rows[1]).toHaveLength(2);
    const message = app.querySelectorAll<HTMLTableRowElement>("table.repo-table tbody tr")[1].cells[1];
    expect(message.colSpan).toBe(5);
    expect(message.dataset.label).toBeUndefined();
    expect(app.querySelector('table.repo-table a[href="/policies/Smana/cloud-native-ref"]')).not.toBeNull();
  });

  it("keeps refused bindings compact in column 1 with an expandable details note", async () => {
    const p = page();
    p.report.bindings![0].accepted = false;
    p.report.bindings![0].reason = "MissingParameter";
    const app = document.createElement("div");
    await mountSettings(app, "/settings/merge-policies", fakeFetch({
      "/api/policy/repositories": { repositories: ["Smana/cloud-native-ref"] },
      "/api/policy/repositories/Smana/cloud-native-ref": p,
    }));
    const details = app.querySelector("table.repo-table details.repository-health")!;
    expect(details).not.toBeNull();
    expect(details.querySelector('summary .state-pill[data-tone="warn"]')?.textContent).toBe("1 refused binding");
    expect(details.querySelector("p")?.textContent).toContain("Refused binding docs-links");
  });

  it("shows no health note for a repository without a refused binding", async () => {
    const synced = page();
    synced.report.repositoryStatus = { namespace: "agent-system", generation: 3, status: { authority: "central", conditions: [
      { type: "Accepted", status: "True" }, { type: "RepositoryFileValid", status: "True" },
      { type: "InSync", status: "False", message: "docs: only in the central config; tests: only in the central config" }] } };
    const legacy = notMigrated();
    const app = document.createElement("div");
    await mountSettings(app, "/settings/merge-policies", fakeFetch({ "/api/policy/repositories": { repositories: ["Smana/synced", "Smana/legacy"] },
      "/api/policy/repositories/Smana/synced": synced, "/api/policy/repositories/Smana/legacy": legacy }));
    expect(app.querySelectorAll(".repository-health")).toHaveLength(0);
  });

  it("labels each cell with its column, for the stacked phone table, and scopes its styles to the settings header", async () => {
    const app = document.createElement("div");
    await mountSettings(app, "/settings/merge-policies", two());
    expect([...app.querySelectorAll("table.repo-table tbody tr")[0].children].map((td) => td.getAttribute("data-label")))
      .toEqual(["Repository", "Merged on its own", "Merged after approval", "Would have merged", "Waited (7 days)", "Closest to going live"]);
    const css = readFileSync(join(__dirname, "../src/app.css"), "utf8");
    expect(css).toMatch(/td:nth-child\(n \+ 2\)\[data-label\]::before \{ content: attr\(data-label\) ": "; \}/);
    expect(css).not.toMatch(/(^|\n)\.policy-conditions\s*\{/);
  });

  it("stacks the evidence table into labelled rows on a phone, Blocks promotion included (gcp-0, 2026-11-25)", async () => {
    const app = document.createElement("div");
    await mountSettings(app, "/settings/evidence", two());
    const t = app.querySelector("table.evidence-table")!;
    expect([...t.querySelectorAll("tbody tr")[0].children].map((td) => td.getAttribute("data-label")))
      .toEqual(["Repository", "Policy", "Mode", "Track record", "Blocks promotion"]);
    const css = readFileSync(join(__dirname, "../src/app.css"), "utf8");
    const phone = css.slice(css.indexOf("@media (max-width: 720px) {\n  .settings .editor-field"));
    expect(phone).toMatch(/\.settings \.evidence-table td\[data-label\]::before/);
    expect(phone).toMatch(/\.settings \.evidence-table thead/);
    expect(phone).toMatch(/\.settings \.evidence-table \{ overflow-x: visible; \}|\.settings \.evidence-table \{/);
  });

  it("uses dashes for decisions an older factory cannot provide", async () => {
    const bare = page();
    bare.report.repositoryStatus = { namespace: "agent-system", generation: 1, status: { conditions: [{ type: "RepositoryFileValid", status: "True" }] } };
    const none = page();
    const app = document.createElement("div");
    await mountSettings(app, "/settings/merge-policies", fakeFetch({ "/api/policy/repositories": { repositories: ["Smana/bare", "Smana/none"] },
      "/api/policy/repositories/Smana/bare": bare, "/api/policy/repositories/Smana/none": none }));
    const from = [...app.querySelectorAll("table.repo-table tbody tr")].map((tr) => tr.children[1].textContent);
    expect(from).toEqual(["-", "-"]);
  });

  // gcp-0, 2026-11-25: every settings page waited on each repository's decisions, a GitHub search
  // of up to 10 s; the overview and the evidence page show none of them, so they never ask.
  it("reads no decisions for the overview or the evidence page", async () => {
    for (const path of ["/settings", "/settings/evidence"]) {
      const calls: string[] = [];
      await mountSettings(document.createElement("div"), path, fakeFetch({ "/api/policy/repositories": { repositories: ["Smana/cloud-native-ref"] },
        "/api/policy/repositories/Smana/cloud-native-ref": page(), "/api/approval-memory/grants": { grants: [] } }, calls));
      expect(calls.filter((c) => c.includes("/decisions"))).toEqual([]);
    }
  });

  it("draws the repository table before its decision counts, then fills them", async () => {
    let answer!: (r: Response) => void;
    const routes = { "/api/policy/repositories": { repositories: ["Smana/cloud-native-ref"] }, "/api/policy/repositories/Smana/cloud-native-ref": page() };
    const base = fakeFetch(routes);
    const get = (async (input: RequestInfo | URL, init?: RequestInit) => String(input).endsWith("/decisions")
      ? new Promise<Response>((res) => { answer = res; }) : base(input, init)) as typeof fetch;
    const app = document.createElement("div");
    const done = mountSettings(app, "/settings/merge-policies", get);
    for (let n = 0; n < 20 && !answer; n++) await settle();
    const cells = () => [...app.querySelectorAll("table.repo-table tbody tr")[0].children].map((td) => td.textContent);
    expect(cells()).toEqual(["Smana/cloud-native-ref", "\u2026", "\u2026", "\u2026", "\u2026", "docs-links 20 (20 needed) Eligible"]);
    answer(new Response(JSON.stringify({ repository: "Smana/cloud-native-ref", since: "2026-10-26", decisions: [
      { at: new Date().toISOString(), pullRequest: 7, head: "a", outcome: "shadow", policy: "docs-links", reason: "shadow_would_arm", rows: { counted: false, files: 0, maxFiles: 0, lines: 0, maxLines: 0 }, commentURL: "" }] })));
    await done;
    expect(cells()).toEqual(["Smana/cloud-native-ref", "0", "0", "1", "0", "docs-links 20 (20 needed) Eligible"]);
  });

  it("counts a report's classes by mode", () => {
    expect(modeCounts(page().report)).toEqual({ live: 1, shadow: 1 });
  });

  it("lists every class's evidence with mode badges, honest live status, folded legend, and client-side filters", async () => {
    const get = fakeFetch({ "/api/policy/repositories": { repositories: ["Smana/cloud-native-ref"] }, "/api/policy/repositories/Smana/cloud-native-ref": page() });
    const app = document.createElement("div");
    await mountSettings(app, "/settings/evidence", get);
    expect(app.textContent).toContain("docs-links");
    const promote = app.querySelector<HTMLAnchorElement>('a.state-pill[data-tone="ok"]')!;
    expect(promote.textContent).toBe("Eligible to promote");
    expect(promote.getAttribute("href")).toBe("/policies/Smana/cloud-native-ref#class-docs-links");
    const liveRow = [...app.querySelectorAll("table.evidence-table tbody tr")][1];
    expect(liveRow.querySelector('.state-pill[data-tone="muted"]')?.textContent).toBe("Already live");
    expect([...app.querySelectorAll("table.evidence-table .mode-badge")].map((b) => b.textContent)).toEqual(["Shadow", "Live"]);
    expect(app.querySelector("details.ladder-legend summary")?.textContent).toBe("How confidence is calculated");
    expect(app.textContent).toContain(LADDER_LEGEND);
    expect([...app.querySelectorAll("thead th")].map((h) => h.textContent)).toEqual(["Repository", "Policy", "Mode", "Track record", "Blocks promotion"]);
    expect(app.textContent).not.toMatch(/Widening|Eligibility|immature|bound /);
    expect(app.querySelectorAll(".ladder-legend")).toHaveLength(1);

    // Filter by status and text
    const visible = () => [...app.querySelectorAll<HTMLElement>("table.evidence-table tbody tr")].filter((tr) => !tr.hidden);
    app.querySelector<HTMLButtonElement>('.evidence-status-filter button[data-status="eligible"]')!.click();
    expect(visible()).toHaveLength(1);
    expect(visible()[0].textContent).toContain("docs-links");
    app.querySelector<HTMLButtonElement>('.evidence-status-filter button[data-status="live"]')!.click();
    expect(visible()).toHaveLength(1);
    expect(visible()[0].textContent).toContain("revert");
    app.querySelector<HTMLButtonElement>('.evidence-status-filter button[data-status="all"]')!.click();
    expect(visible()).toHaveLength(2);
  });

  it("distinguishes refused bindings from pending GitHub reads on the evidence page", async () => {
    const p = page();
    delete p.report.classes[0].evidence;
    p.report.bindings![0].accepted = false;
    p.report.bindings![0].reason = "MissingParameter";
    const app = document.createElement("div");
    await mountSettings(app, "/settings/evidence", fakeFetch({
      "/api/policy/repositories": { repositories: ["Smana/cloud-native-ref"] },
      "/api/policy/repositories/Smana/cloud-native-ref": p,
    }));
    const row0 = app.querySelectorAll("table.evidence-table tbody tr")[0];
    expect(row0.querySelector('.state-pill[data-tone="warn"]')?.textContent).toBe("Binding refused");
    expect(row0.textContent).not.toContain("reading GitHub");
    expect(app.querySelector(".evidence-age")).toBeNull();
  });
});

describe("the decision timeline", () => {
  it("renders each decision's rows, revisions and links", async () => {
    const app = document.createElement("div");
    const live = page();
    live.report.classes.find((c) => c.class === "docs-links")!.mode = "live";
    await mountSettings(app, "/settings/merge-policies/Smana/cloud-native-ref/decisions/24", fakeFetch({
      "/api/policy/repositories/Smana/cloud-native-ref?summary=1": live,
      "/api/policy/repositories/Smana/cloud-native-ref/decisions/24": { repository: "Smana/cloud-native-ref", pullRequest: 24, decisions: [{
        at: "2026-10-01T00:00:00Z", head: "a24bcdef0123", class: "docs-links", verdict: "human", reason: "patch_too_large",
        steps: [{ row: "fixed_base", status: "passed" }, { row: "class", status: "refused", detail: "patch_too_large" }, { row: "grant", status: "recorded", detail: "no grant used" }],
        revisions: [{ row: "repository policy", status: "recorded", detail: "sha256 0123456789ab, dual=agree" }],
        commentURL: "https://github.com/Smana/cloud-native-ref/pull/24#issuecomment-1", policyURL: "https://github.com/Smana/cloud-native-ref/commits/HEAD/.github/maku.yaml" }] } }));
    const crumb = app.querySelector('nav.breadcrumb[aria-label="Breadcrumb"]');
    expect(crumb?.textContent).toContain("Smana/cloud-native-ref");
    expect(crumb?.textContent).toContain("PR #24");
    const h2 = app.querySelector("section.timeline h2")!;
    expect(h2.textContent).toContain("Waited for a maintainer");
    expect(h2.textContent).toContain("docs-links");
    expect(h2.textContent).toContain("it changes more files or lines than its policy allows");
    expect(h2.querySelector("time")?.getAttribute("datetime")).toBe("2026-10-01T00:00:00Z");
    expect(h2.querySelector("code")?.textContent).toBe("head a24bcde");
    expect(app.querySelectorAll("tr.timeline-row-fail")).toHaveLength(1);
    expect(app.querySelector('tr.timeline-row-fail .state-pill[data-tone="bad"]')?.textContent).toBe("Refused");
    expect(app.querySelector('section.timeline .state-pill[data-tone="ok"]')?.textContent).toBe("Passed");
    expect(app.querySelector('section.timeline .state-pill[data-tone="muted"]')?.textContent).toBe("Recorded");
    expect(app.textContent).toContain("sha256 0123456789ab");
    expect(app.querySelector('a[href="https://github.com/Smana/cloud-native-ref/pull/24#issuecomment-1"]')).not.toBeNull();
    await vi.waitFor(() => expect(app.querySelector("a.decision-rule-link")).not.toBeNull());
    const rule = app.querySelector<HTMLAnchorElement>("a.decision-rule-link")!;
    expect(rule).not.toBeNull();
    expect(rule.textContent).toBe("Create approval rule");
    expect(rule.getAttribute("href")).toBe("/policies/approval-memory?repository=Smana%2Fcloud-native-ref&class=docs-links&pr=24");
  });
  it("says so when the pull request has no decision", async () => {
    const app = document.createElement("div");
    await mountSettings(app, "/settings/merge-policies/Smana/cloud-native-ref/decisions/9", fakeFetch({
      "/api/policy/repositories/Smana/cloud-native-ref/decisions/9": { repository: "Smana/cloud-native-ref", pullRequest: 9, decisions: [] } }));
    expect(app.textContent).toContain("recorded no decision");
  });
  it("links a comment it cannot read, and does not say there was no decision", async () => {
    const app = document.createElement("div");
    const url = "https://github.com/Smana/cloud-native-ref/pull/9#issuecomment-1";
    await mountSettings(app, "/settings/merge-policies/Smana/cloud-native-ref/decisions/9", fakeFetch({
      "/api/policy/repositories/Smana/cloud-native-ref/decisions/9": { repository: "Smana/cloud-native-ref", pullRequest: 9, decisions: [], unread: [url] } }));
    expect(app.textContent).toContain("A decision may be missing here");
    expect(app.textContent).not.toContain("recorded no decision");
    expect(app.querySelector(`a[href="${url}"]`)).not.toBeNull();
  });
});

// The live bug (v0.40.1): the factory read the evidence on the page's request, and the page showed
// nothing. It now answers the classes at once, their evidence pending, and fills them in place.
describe("pending evidence", () => {
  const pendingPage = (): RepositoryPage => {
    const p = page();
    p.report.classes = p.report.classes.map(({ evidence: _, ...c }) => c);
    delete p.report.evidenceAt;
    return p;
  };
  const was = { ...poll };
  afterEach(() => Object.assign(poll, was));

  it("renders each class as computing, offers no promotion, and keeps the bindings editor", async () => {
    poll.times = 0;
    const app = document.createElement("div");
    await mountSettings(app, "/settings/merge-policies/Smana/cloud-native-ref", fakeFetch({ "/api/policy/repositories/Smana/cloud-native-ref": pendingPage() }));
    const cards = [...app.querySelectorAll(".policy-classes .class-card")];
    expect(cards).toHaveLength(2);
    expect(app.querySelectorAll(".policy-classes .evidence-reading")).toHaveLength(0);
    expect(app.querySelector(".policy-classes")?.textContent?.split(READING)).toHaveLength(2); // said once
    expect([...app.querySelectorAll("button")].some((b) => b.textContent === "Promote to live")).toBe(false);
    expect(app.querySelector(".policy-classes .evidence-age")?.textContent).toBe(READING);
    expect(app.querySelector("section.binding-editor")).not.toBeNull();
  });

  it("fills the classes in place once the evidence is read, leaving the bindings editor as it was", async () => {
    poll.every = 1;
    poll.times = 5;
    const routes: Record<string, unknown> = { "/api/policy/repositories/Smana/cloud-native-ref": pendingPage() };
    const app = document.createElement("div");
    await mountSettings(app, "/settings/merge-policies/Smana/cloud-native-ref", fakeFetch(routes));
    const editor = app.querySelector("section.binding-editor");
    const ready = page();
    ready.report.evidenceAt = "2026-11-08T00:05:00Z";
    routes["/api/policy/repositories/Smana/cloud-native-ref"] = ready;
    await expect.poll(() => app.querySelector(".policy-classes")?.textContent).toContain("20 agreed (20 needed)");
    expect(app.querySelector(".policy-classes .evidence-age")?.textContent).toMatch(/^Evidence read .+\.$/);
    expect(app.querySelector(".policy-classes .evidence-age time")?.getAttribute("datetime")).toBe("2026-11-08T00:05:00Z");
    expect(app.querySelector("section.binding-editor")).toBe(editor);
    expect([...app.querySelectorAll("button")].filter((b) => b.textContent === "Promote to live")).toHaveLength(1);
  });

  it("writes the repository's hardening readiness, ready or not, never its gaps (H5)", async () => {
    expect(hardeningLine({ repository: "o/r", hardened: true })).toBe("Hardened: every readiness fact holds.");
    expect(hardeningLine({ repository: "o/r", hardened: false })).toBe("Not hardened: an operator can see which readiness facts are missing.");
    expect(hardeningLine({ repository: "o/r", hardened: false, missing: ["error"] })).toBe("Hardening readiness could not be read just now.");
    const p = page();
    p.report.hardening = { repository: p.report.repository, hardened: false };
    const app = document.createElement("div");
    await mountSettings(app, "/settings/merge-policies/Smana/cloud-native-ref",
      fakeFetch({ "/api/policy/repositories/Smana/cloud-native-ref": p, "/api/policy/repositories": { repositories: [] } }));
    const row = app.querySelector(".hardening-readiness");
    expect(row?.textContent).toBe("Not hardened: an operator can see which readiness facts are missing.");
    expect((row as HTMLElement | null)?.dataset.hardened).toBe("false");
  });

  it("says why the evidence shown is older", () => {
    const r = page().report;
    const text = (xs: (string | Node)[]) => { const p = document.createElement("p"); p.append(...xs); return p.textContent; };
    const now = Date.parse("2026-11-08T02:00:00Z");
    expect(text(evidenceAge({ ...r, evidenceAt: "2026-11-08T00:00:00Z", evidenceError: "rate_limited" }, now)))
      .toBe("Evidence read 2 h ago (the newest read failed: GitHub refused more reads for now).");
    expect(text(evidenceAge({ ...r, evidenceAt: undefined, evidenceError: "deadline_exceeded" }, now))).toBe(`${READING} (the last read failed: GitHub took too long to answer)`);
  });

  it("writes a pending class on the evidence page", async () => {
    poll.times = 0;
    const app = document.createElement("div");
    await mountSettings(app, "/settings/evidence", fakeFetch({ "/api/policy/repositories": { repositories: ["Smana/cloud-native-ref"] },
      "/api/policy/repositories/Smana/cloud-native-ref": pendingPage() }));
    expect(app.querySelector(".evidence-age")?.textContent).toBe("Reading evidence for 2 classes\u2026");
    const cells = [...app.querySelectorAll("tbody tr")].flatMap((tr) => [tr.children[3], tr.children[4]]);
    expect(cells.map((c) => c.textContent)).toEqual(Array(4).fill("reading GitHub\u2026"));
    expect(cells.every((c) => c.querySelector(".reading"))).toBe(true);
  });
});

// #629: a cold pod answers no evidence and starts reading it; the page polled never again.
describe("the evidence page polls", () => {
  const was = { ...poll };
  afterEach(() => Object.assign(poll, was));
  const cold = (): RepositoryPage => {
    const p = page();
    p.report.classes = p.report.classes.map(({ evidence: _, ...c }) => c);
    delete p.report.evidenceAt;
    return p;
  };

  it("fills the rows once the evidence is read, and drops the reading line", async () => {
    poll.every = 1;
    poll.times = 5;
    const routes: Record<string, unknown> = { "/api/policy/repositories": { repositories: ["Smana/cloud-native-ref"] },
      "/api/policy/repositories/Smana/cloud-native-ref": cold() };
    const app = document.createElement("div");
    document.body.append(app);
    try {
      await mountSettings(app, "/settings/evidence", fakeFetch(routes));
      expect(app.querySelector(".evidence-age")?.textContent).toBe("Reading evidence for 2 classes\u2026");
      routes["/api/policy/repositories/Smana/cloud-native-ref"] = page();
      await expect.poll(() => app.querySelector("tbody")?.textContent).toContain("20 agreed (20 needed)");
      expect(app.querySelector(".evidence-age")).toBeNull();
      expect(app.querySelectorAll("tbody .reading")).toHaveLength(0);
      expect(app.querySelectorAll("table")).toHaveLength(1);
    } finally { app.remove(); }
  });

  it("shows a retry notice when polling exhausts while evidence is still pending", async () => {
    poll.every = 1;
    poll.times = 2;
    const app = document.createElement("div");
    document.body.append(app);
    try {
      await mountSettings(app, "/settings/evidence", fakeFetch({
        "/api/policy/repositories": { repositories: ["Smana/cloud-native-ref"] },
        "/api/policy/repositories/Smana/cloud-native-ref": cold(),
      }));
      await expect.poll(() => app.querySelector(".evidence-age")?.textContent)
        .toBe("Evidence is still updating \u2014 reload to check again.");
    } finally { app.remove(); }
  });

  it("says why a repository's evidence read failed", async () => {
    poll.times = 0;
    const p = cold();
    p.report.evidenceError = "rate_limited";
    const app = document.createElement("div");
    await mountSettings(app, "/settings/evidence", fakeFetch({ "/api/policy/repositories": { repositories: ["Smana/cloud-native-ref"] },
      "/api/policy/repositories/Smana/cloud-native-ref": p }));
    expect(app.querySelector(".evidence-error")?.textContent).toBe("Smana/cloud-native-ref: the last evidence read failed: GitHub refused more reads for now");
  });

  it("writes agreed decisions past the minimum as a count, not N of M", () => {
    expect(trackRecord(ev({ clean: 9, minimum: 5 })).textContent).toMatch(/^9 agreed \(5 needed\) · /);
    expect(trackRecord(ev({ clean: 3, minimum: 5 })).textContent).toMatch(/^3 of 5 agreed · /);
  });
});

describe("a bound repository's header, and a repository not migrated", () => {
  const was = { ...poll };
  afterEach(() => Object.assign(poll, was));
  const mountWith = async (p: RepositoryPage) => {
    poll.times = 0;
    const app = document.createElement("div");
    await mountSettings(app, "/settings/merge-policies/Smana/cloud-native-ref", fakeFetch({ "/api/policy/repositories/Smana/cloud-native-ref": p }));
    return app;
  };
  // differs is page() whose Repository is accepted, its file valid and two differences out of sync.
  const differs = (): RepositoryPage => {
    const p = page();
    p.report.repositoryStatus!.status.conditions = [{ type: "Accepted", status: "True" }, { type: "RepositoryFileValid", status: "True" },
      { type: "InSync", status: "False", reason: "Diverges", message: "docs: only in the Repository; tests: only in the Repository" }];
    return p;
  };

  it("edits the bindings under central authority, and says the Repository manifest is committed by pull request", async () => {
    const app = await mountWith(page());
    expect([...app.querySelectorAll("h2")].map((h) => h.textContent)).toContain("Bindings editor");
    expect(app.querySelector(".binding-editor .editor-footer")?.textContent).toContain("Copy or download the Repository manifest");
    expect(app.textContent).not.toContain("Policy editor");
  });

  it("points to the file under repository authority, with no editor, and says the file decides", async () => {
    const p = page();
    p.report.repositoryStatus!.status.authority = "repository";
    p.report.repositoryStatus!.status.conditions = [{ type: "RepositoryFileValid", status: "False", message: "line 3" }];
    const app = await mountWith(p);
    expect(app.querySelector(".policy-editor")).toBeNull();
    expect(app.textContent).toContain("The bindings are in .github/maku.yaml, which decides the policies: edit them there, by pull request.");
    expect(app.querySelector(".policy-header")?.textContent).toContain("repository");
    expect(app.querySelector(".policy-authority")?.textContent).toBe("The repository's .github/maku.yaml decides the policies; the Repository defers to it.");
    const fl = app.querySelector(".file-line")!;
    expect(fl.getAttribute("data-prominent")).toBe("true");
    expect(fl.textContent).toContain("auto-merge is paused");
  });

  it("shows only the unhealthy condition and the mode legend", async () => {
    const app = await mountWith(differs());
    const headers = app.querySelectorAll("header.policy-header");
    expect(headers).toHaveLength(1);
    const h = headers[0];
    const dl = [...h.querySelectorAll("dt")].map((dt) => [dt.textContent, dt.nextElementSibling?.textContent]);
    expect(dl).toEqual([["Repository", "cloud-native-ref"], ["Namespace", "agent-system"], ["Authority", "central"]]);
    const chips = [...h.querySelectorAll(".policy-condition")].map((c) => [c.textContent, c.getAttribute("data-tone")]);
    expect(chips).toEqual([["Not in sync: 2 differences", "warn"]]);
    expect([...app.querySelectorAll(".mode-legend .mode-badge")].map((b) => b.textContent)).toEqual(["Live", "Shadow", "Off"]);
    expect(app.querySelector(".mode-legend")?.textContent).toContain("records what it would do, merges nothing");
    expect(app.querySelector(".class-source")).toBeNull();
    // Duplicate drift paragraph is omitted when policy-header already shows "Not in sync: N differences".
    expect(app.querySelector(".file-line")).toBeNull();
  });

  it("shows each condition's message as text: the differences listed under the chips, another message as a line", async () => {
    const p = page();
    p.report.repositoryStatus!.status.conditions = [{ type: "Accepted", status: "False", reason: "Invalid", message: "spec.mergePolicies[0]: unknown key" },
      { type: "InSync", status: "False", reason: "Diverges", message: "docs: only in the Repository; tests: only in the Repository" }];
    const h = (await mountWith(p)).querySelector("header.policy-header")!;
    const d = h.querySelector("details.policy-differences")!;
    expect(d.querySelector("summary")?.textContent).toBe("What differs");
    expect([...d.querySelectorAll("li")].map((li) => li.textContent)).toEqual(["docs: only in the Repository", "tests: only in the Repository"]);
    expect(h.querySelector(".policy-condition-message")?.textContent).toBe("Refused: spec.mergePolicies[0]: unknown key");
  });

  it("keeps generation out of the page and shows when the policy was read", async () => {
    const p = page();
    p.report.repositoryStatus!.generation = 4;
    p.report.repositoryStatus!.status.observedGeneration = 3;
    const header = (await mountWith(p)).querySelector("header.policy-header")!;
    expect([...header.querySelectorAll("dt")].some((dt) => dt.textContent === "Generation")).toBe(false);
    const read = header.querySelector(".policy-read time");
    expect(read?.getAttribute("datetime")).toBe(p.report.readAt);
  });

  it("folds a policy file error into the file line: one line, never a second notice", async () => {
    const p = page();
    p.report.policyError = "invalid";
    const app = await mountWith(p);
    expect(app.querySelector(".file-line")?.textContent).toBe(".github/maku.yaml is invalid; the Repository serves the classes.");
    expect(app.textContent).not.toContain("the central classes are shown");
    const legacy = notMigrated();
    legacy.report.policyError = "invalid";
    const l = await mountWith(legacy);
    expect([...l.querySelectorAll("p")].filter((x) => x.textContent?.includes("policy file is invalid")).map((x) => x.className)).toEqual(["file-line"]);
  });

  it("renders a repository with no Repository read-only: the notice, the cards, no editor", async () => {
    const app = await mountWith(notMigrated());
    expect(app.querySelector(".not-migrated")?.textContent).toBe("Not migrated yet: maku config migrate prints its Repository.");
    expect(app.querySelector(".policy-header")).toBeNull();
    expect(app.querySelector(".policy-editor")).toBeNull();
    expect(app.querySelectorAll(".class-card")).toHaveLength(2);
    expect(app.querySelector(".policy-sentence")?.textContent).toBe("This factory does not say what checks this policy's meaning. Update Maku to see it.");
  });
});

describe("the filter", () => {
  const was = { ...poll };
  afterEach(() => { Object.assign(poll, was); history.replaceState(null, "", "/"); });
  const repos = ["Smana/a", "Smana/b", "Smana/cloud-native-ref", "Smana/d"];
  const manyClasses = (): RepositoryPage => {
    const p = page();
    p.report.classes = ["alpha", "beta", "gamma", "delta"].map((class_, i) => ({ class: class_, source: "repository", mode: i === 3 ? "live" : "shadow", evidence: ev() }));
    return p;
  };

  it("filters the repository table rows by repository and Repository object name", async () => {
    const routes: Record<string, unknown> = { "/api/policy/repositories": { repositories: repos } };
    for (const r of repos) routes[`/api/policy/repositories/${r}`] = page();
    const app = document.createElement("div");
    await mountSettings(app, "/settings/merge-policies", fakeFetch(routes));
    const input = app.querySelector<HTMLInputElement>(".filter input")!;
    expect(input.name).toBe("q");
    expect(input.placeholder).toBe("Filter by owner/name\u2026");
    expect(input.spellcheck).toBe(false);
    expect(input.autocomplete).toBe("off");
    input.value = "cloud-native";
    input.dispatchEvent(new Event("input"));
    expect([...app.querySelectorAll<HTMLElement>("table.repo-table tbody tr")].filter((tr) => !tr.hidden)).toHaveLength(4); // every row's Repository is cloud-native-ref
    input.value = "smana/d";
    input.dispatchEvent(new Event("input"));
    expect([...app.querySelectorAll<HTMLElement>("table.repo-table tbody tr")].filter((tr) => !tr.hidden).map((tr) => tr.children[0].textContent)).toEqual(["Smana/d"]);
  });

  it("matches the table on the repository and Repository object names only, never the counts or the closest class", async () => {
    const routes: Record<string, unknown> = { "/api/policy/repositories": { repositories: repos } };
    for (const r of repos) routes[`/api/policy/repositories/${r}`] = page();
    const app = document.createElement("div");
    await mountSettings(app, "/settings/merge-policies", fakeFetch(routes));
    const input = app.querySelector<HTMLInputElement>(".filter input")!;
    const shown = () => [...app.querySelectorAll<HTMLElement>("table.repo-table tbody tr")].filter((tr) => !tr.hidden).length;
    for (const q of ["shadow", "docs-links", "unknown"]) {
      input.value = q;
      input.dispatchEvent(new Event("input"));
      expect(shown(), q).toBe(0);
    }
  });

  it("offers no field over a short table", async () => {
    const app = document.createElement("div");
    await mountSettings(app, "/settings/merge-policies", fakeFetch({ "/api/policy/repositories": { repositories: ["Smana/cloud-native-ref"] }, "/api/policy/repositories/Smana/cloud-native-ref": page() }));
    expect(app.querySelector(".filter input")).toBeNull();
  });

  it("filters the class cards by name and mode, and keeps the filter when the poll redraws", async () => {
    poll.every = 1;
    poll.times = 5;
    const pending = manyClasses();
    pending.report.classes = pending.report.classes.map(({ evidence: _, ...c }) => c);
    delete pending.report.evidenceAt;
    const routes: Record<string, unknown> = { "/api/policy/repositories/Smana/cloud-native-ref": pending };
    const app = document.createElement("div");
    await mountSettings(app, "/settings/merge-policies/Smana/cloud-native-ref", fakeFetch(routes));
    const input = app.querySelector<HTMLInputElement>(".filter input")!;
    const visible = () => [...app.querySelectorAll<HTMLElement>("article.class-card")].filter((c) => !c.hidden).map((c) => c.id);
    input.value = "alpha";
    input.dispatchEvent(new Event("input"));
    expect(visible()).toEqual(["class-alpha"]);
    input.value = "LIVE";
    input.dispatchEvent(new Event("input"));
    expect(visible()).toEqual(["class-delta"]); // by the mode badge
    input.value = "beta";
    input.dispatchEvent(new Event("input"));
    expect(visible()).toEqual(["class-beta"]);
    const ready = manyClasses();
    ready.report.evidenceAt = "2026-11-08T00:05:00Z";
    routes["/api/policy/repositories/Smana/cloud-native-ref"] = ready;
    await expect.poll(() => app.querySelector(".policy-classes")?.textContent).toContain("20 agreed (20 needed)");
    expect(visible()).toEqual(["class-beta"]);
    expect(app.querySelector(".filter-count")?.textContent).toBe("1 of 4 policies");
  });

  it("shares one /api/install probe on /system and streams /policies rows via ?summary=1", async () => {
    // /system must not fire a duplicate /api/install request alongside mountPrimaryNav.
    const sysCalls: string[] = [];
    await mountSettings(document.createElement("div"), "/system", fakeFetch({
      "/api/install": { unsafe: [], version: "v0.59.0", environment: { broker: { version: "v0.59.0", authMode: "oidc" } } },
    }, sysCalls));
    expect(sysCalls.filter((c) => c === "GET /api/install")).toHaveLength(1);

    // /policies paints a skeleton first, fetches repositories+policies in parallel, requests ?summary=1,
    // and fills fast rows before slower ones finish.
    let resolveSlow!: (r: Response) => void;
    const polCalls: string[] = [];
    const fastPage = page();
    const slowPage = page();
    slowPage.report.repository = "Smana/slow-repo";
    const get = (async (input: RequestInfo | URL) => {
      const path = String(input);
      polCalls.push(path);
      if (path === "/api/policy/repositories") {
        return new Response(JSON.stringify({ repositories: ["Smana/cloud-native-ref", "Smana/slow-repo"] }), { status: 200 });
      }
      if (path === "/api/policy/policies") {
        return new Response(JSON.stringify({ policies: [] }), { status: 200 });
      }
      if (path === "/api/policy/repositories/Smana/cloud-native-ref?summary=1") {
        return new Response(JSON.stringify({ repository: "Smana/cloud-native-ref", report: fastPage.report }), { status: 200 });
      }
      if (path === "/api/policy/repositories/Smana/slow-repo?summary=1") {
        return new Promise<Response>((res) => { resolveSlow = res; });
      }
      return new Response(JSON.stringify({ error: "not_found" }), { status: 404 });
    }) as typeof fetch;

    const app = document.createElement("div");
    const done = mountSettings(app, "/policies", get);
    // Loading skeleton is painted immediately before /api/policy/repositories resolves.
    expect(app.querySelector("main .skeleton")).not.toBeNull();
    for (let n = 0; n < 20 && !resolveSlow; n++) await settle();
    // Fast row is already populated while the slow repo is still pending.
    const trs = app.querySelectorAll<HTMLTableRowElement>("table.repo-table tbody tr");
    expect(trs).toHaveLength(2);
    expect(trs[0].cells[5].textContent).toContain("docs-links");
    expect(trs[1].cells[5].textContent).toBe("\u2026");
    resolveSlow(new Response(JSON.stringify({ repository: "Smana/slow-repo", report: slowPage.report }), { status: 200 }));
    await done;
    expect(trs[1].cells[5].textContent).toContain("docs-links");
    expect(polCalls).toContain("/api/policy/repositories/Smana/cloud-native-ref?summary=1");
    expect(polCalls).toContain("/api/policy/repositories/Smana/slow-repo?summary=1");
  });
});

// A repository whose read failed lost its link, and no failed page offered a way to try again.
describe("a read that failed", () => {
  const retry = (el: ParentNode) => el.querySelector<HTMLButtonElement>('[data-act="retry"]')!;
  const repo = "/api/policy/repositories/Smana/cloud-native-ref";
  it.each(["/policies", "/policies/evidence", "/policies/Smana/cloud-native-ref", "/policies/decisions/Smana/cloud-native-ref/7", "/policies/policies/dead-links", "/system"])(
    "%s says why and Retry reads it again", async (path) => {
      const app = document.createElement("div");
      const calls: string[] = [];
      await mountSettings(app, path, fakeFetch({}, calls));
      expect(app.querySelector(".fetch-error .notice")!.textContent).not.toBe("");
      const n = calls.length;
      retry(app).click();
      await settle();
      expect(calls.length).toBeGreaterThan(n);
    });
  it("keeps the link of a repository that cannot be read, and Retry fills its row", async () => {
    const app = document.createElement("div");
    const routes: Record<string, unknown> = { "/api/policy/repositories": { repositories: ["Smana/cloud-native-ref"] } };
    await mountSettings(app, "/policies", fakeFetch(routes));
    const row = () => app.querySelector<HTMLTableRowElement>("table.repo-table tbody tr")!;
    expect(row().querySelector("a")!.getAttribute("href")).toBe("/policies/Smana/cloud-native-ref");
    routes[repo] = page();
    retry(row()).click();
    await vi.waitFor(() => expect(row().lastElementChild!.textContent).toContain("Eligible"));
    expect(app.querySelectorAll("table.repo-table tbody tr")).toHaveLength(1);
  });
  it("offers Retry on the Evidence page's row and on the recent decisions", async () => {
    const app = document.createElement("div");
    const routes: Record<string, unknown> = { "/api/policy/repositories": { repositories: ["Smana/cloud-native-ref"] } };
    await mountSettings(app, "/policies/evidence", fakeFetch(routes));
    routes[repo] = page();
    retry(app).click();
    await vi.waitFor(() => expect(app.querySelector(".evidence-table")!.textContent).toContain("Eligible"));
    const one = document.createElement("div");
    await mountSettings(one, "/policies/Smana/cloud-native-ref", fakeFetch(routes));
    await vi.waitFor(() => expect(one.textContent).toContain("The recent decisions could not be read."));
    routes[`${repo}/decisions`] = { days: 7, decisions: [] };
    retry(one).click();
    await vi.waitFor(() => expect(one.textContent).not.toContain("could not be read"));
  });
});
