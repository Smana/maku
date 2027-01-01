// SPDX-License-Identifier: Apache-2.0

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { tabOf } from "../src/repository-page";
import { mountSettings, poll, type Condition, type RepositoryPage } from "../src/settings";
import { boundPage } from "./bound-fixture";

const REPO = "Smana/ai-native-ref";
const HREF = `/policies/${REPO}`;
const API = `/api/policy/repositories/${REPO}`;

// healthy is the bound page with nothing refused and every condition the factory writes.
const healthy = (conditions: Condition[] = ["Accepted", "BindingsValid", "RoutinesValid", "InSync", "Connected", "Ready", "ConfigValid", "PrivateCode"].map((type) => ({ type, status: "True" }))): RepositoryPage => {
  const p = boundPage();
  p.report.bindings!.forEach((b) => { b.accepted = true; delete b.reason; });
  const st = p.report.repositoryStatus!.status;
  st.classes = [];
  st.conditions = [...conditions, { type: "Paused", status: "False" }];
  return p;
};

type Answers = Record<string, unknown>;
const answers = (routes: Answers, calls: string[] = []): typeof fetch => (async (input: RequestInfo | URL, init?: RequestInit) => {
  const path = String(input);
  calls.push(`${init?.method ?? "GET"} ${path}`);
  const v = routes[path];
  if (v === undefined) return new Response('{"error":"not_found"}', { status: 404 });
  return new Response(JSON.stringify(v), { status: 200 });
}) as typeof fetch;

const was = { ...poll };
let app: HTMLElement;
beforeEach(() => {
  app = document.createElement("div");
  document.body.append(app);
  poll.times = 0;
});
afterEach(() => { Object.assign(poll, was); app.remove(); history.replaceState(null, "", "/"); });

const mount = async (address: string, routes: Answers = { [API]: healthy() }, calls?: string[]) => {
  history.replaceState(null, "", address);
  await mountSettings(app, HREF, answers(routes, calls));
};
const tab = (name: string) => [...app.querySelectorAll<HTMLAnchorElement>(".page-tabs a")].find((a) => a.textContent === name)!;
const current = () => app.querySelector('.page-tabs a[aria-current="page"]')?.textContent;
const shown = () => [...app.querySelectorAll<HTMLElement>("main > section")].filter((s) => !s.hidden).map((s) => s.getAttribute("aria-label"));

describe("a repository page's tabs", () => {
  it.each([
    ["", "", "policies"], ["?tab=policies", "", "policies"], ["?tab=nope", "", "policies"], ["?tab=decisions", "", "decisions"], ["?tab=edit", "", "edit"],
    ["?tab=edit", "#class-docs", "policies"], ["", "#binding-docs", "edit"], ["?tab=edit", "#binding-docs", "edit"],
  ])("reads %s%s as %s", (search, hash, want) => expect(tabOf(search, hash)).toBe(want));

  it("are Policies, Decisions and Edit, each with an address, one shown at a time", async () => {
    await mount(HREF);
    expect([...app.querySelectorAll(".page-tabs a")].map((a) => [a.textContent, a.getAttribute("href")])).toEqual(
      [["Policies", HREF], ["Decisions", `${HREF}?tab=decisions`], ["Edit", `${HREF}?tab=edit`]]);
    expect([current(), shown()]).toEqual(["Policies", ["Policies"]]);
    tab("Edit").click();
    expect([location.search, current(), shown()]).toEqual(["?tab=edit", "Edit", ["Edit"]]);
    expect(document.activeElement).toBe(tab("Edit"));
  });

  it.each([["?tab=decisions", "Decisions"], ["?tab=edit", "Edit"], ["#binding-docs-links", "Edit"], ["?tab=edit#class-docs-links", "Policies"]])(
    "opens %s on %s", async (address, want) => {
      await mount(HREF + address);
      expect([current(), shown()]).toEqual([want, [want]]);
    });

  it("follow Back, and keep what was typed on another tab", async () => {
    await mount(`${HREF}?tab=edit`);
    const field = app.querySelector<HTMLTextAreaElement>('[data-field="docs-links allowedFiles"]')!;
    field.value = "^docs/";
    tab("Policies").click();
    history.back();
    await vi.waitFor(() => expect(current()).toBe("Edit"));
    expect(app.querySelector('[data-field="docs-links allowedFiles"]')).toBe(field);
    expect(field.value).toBe("^docs/");
  });

  it("leave a click with a modifier, and a link to another page, to the browser", async () => {
    await mount(HREF);
    const e = new MouseEvent("click", { bubbles: true, cancelable: true, ctrlKey: true });
    const seen: boolean[] = [];
    app.addEventListener("click", (x) => { seen.push(x.defaultPrevented); x.preventDefault(); });
    tab("Edit").dispatchEvent(e);
    app.querySelector<HTMLAnchorElement>('a[href="/policies/policies/docs-links"]')!.click();
    expect(seen).toEqual([false, false]);
    expect(current()).toBe("Policies");
  });

  it("take #class-<name> to that policy, focus it, and mark it", async () => {
    await mount(`${HREF}#class-docs-links`);
    const card = document.getElementById("class-docs-links")!;
    expect(document.activeElement).toBe(card.querySelector("summary"));
    expect(card.querySelector("details")!.open).toBe(true);
    expect(card.dataset.linked).toBe("true");
    tab("Edit").click();
    app.querySelector<HTMLAnchorElement>('#class-dead-links a[href$="#binding-dead-links"]')!.click(); // the way to its binding
    expect(location.hash).toBe("#binding-dead-links");
    expect(document.getElementById("binding-dead-links")!.contains(document.activeElement)).toBe(true);
  });

  it("read the decisions only when their tab first opens, and offer Retry when they cannot be read", async () => {
    const calls: string[] = [];
    const routes: Answers = { [API]: healthy() };
    await mount(HREF, routes, calls);
    expect(calls).not.toContain(`GET ${API}/decisions`);
    tab("Decisions").click();
    await vi.waitFor(() => expect(app.querySelector(".recent-decisions")!.textContent).toContain("could not be read"));
    routes[`${API}/decisions`] = { repository: REPO, since: "", decisions: [] };
    app.querySelector<HTMLButtonElement>('.recent-decisions [data-act="retry"]')!.click();
    await vi.waitFor(() => expect(app.querySelector(".recent-decisions")!.textContent).toBe("No decision was recorded in the last 30 days."));
    tab("Policies").click();
    tab("Decisions").click();
    expect(calls.filter((c) => c.endsWith("/decisions"))).toHaveLength(2);
    expect(app.querySelector(".recent-decisions")?.getAttribute("aria-live")).toBe("polite");
  });

  it("validates the pull request lookup input inline and sets numeric inputmode and autocomplete off", async () => {
    await mount(`${HREF}?tab=decisions`);
    const form = app.querySelector<HTMLFormElement>("form.timeline-form")!;
    const pr = form.querySelector<HTMLInputElement>('input[name="pr"]')!;
    const err = form.querySelector<HTMLElement>(".timeline-error")!;
    expect(pr.getAttribute("inputmode")).toBe("numeric");
    expect(pr.autocomplete).toBe("off");
    expect(err.getAttribute("role")).toBe("alert");
    expect(err.hidden).toBe(true);

    for (const bad of ["", "0", "-5", "1.5"]) {
      pr.value = bad;
      form.dispatchEvent(new Event("submit", { cancelable: true }));
      expect(err.hidden, bad || "empty").toBe(false);
      expect(err.textContent, bad || "empty").toBe("Enter a positive pull request number.");
      expect(pr.getAttribute("aria-invalid"), bad || "empty").toBe("true");
      expect(document.activeElement, bad || "empty").toBe(pr);
    }

    pr.value = "42";
    pr.dispatchEvent(new Event("input"));
    expect(err.hidden).toBe(true);
    expect(pr.getAttribute("aria-invalid")).toBeNull();
  });
});

describe("a repository's health", () => {
  const header = () => app.querySelector<HTMLElement>(".policy-header")!;
  const chips = () => [...header().querySelectorAll<HTMLElement>(".policy-condition")].map((c) => [c.textContent, c.dataset.tone]);

  it("is one line when every condition holds", async () => {
    await mount(HREF);
    expect(header().querySelector(".policy-allwell")!.textContent).toBe("Connected and valid");
    expect(chips()).toEqual([]);
  });

  it("gives a chip to each problem only, in words", async () => {
    await mount(HREF, { [API]: healthy([{ type: "Connected", status: "False", message: "the App is not installed" }, { type: "Ready", status: "False", message: "x" },
      { type: "ConfigValid", status: "True" }, { type: "RoutinesValid", status: "Unknown" }]) });
    expect(chips()).toEqual([["Not connected", "bad"]]);
    expect(header().querySelector(".policy-condition-message")!.textContent).toBe("Not connected: the App is not installed");
    expect(header().querySelector(".policy-allwell")).toBeNull();
    expect(header().textContent).not.toMatch(/True|False|Unknown|RoutinesValid/);
  });

  it("says Not ready when nothing else says why", async () => {
    await mount(HREF, { [API]: healthy([{ type: "Ready", status: "False", message: "pending" }]) });
    expect(chips()).toEqual([["Not ready", "bad"]]);
  });

  it("does not call valid what was not checked", async () => {
    await mount(HREF, { [API]: healthy([{ type: "Accepted", status: "True" }, { type: "Connected", status: "Unknown", reason: "NotChecked" }]) });
    expect(header().querySelector(".policy-allwell")!.textContent).toBe("No problem found. Connection not checked yet.");
  });

  it("says once that the file differs, and folds the repository's settings", async () => {
    await mount(HREF, { [API]: healthy([{ type: "InSync", status: "False", reason: "Diverges", message: "a: x; b: y" }]) });
    expect(chips()).toEqual([["Not in sync: 2 differences", "warn"]]);
    expect(app.querySelector(".file-line")).toBeNull();
    const fold = header().querySelector<HTMLDetailsElement>("details.repository-merge")!;
    expect(fold.open).toBe(false);
    expect([...fold.querySelectorAll("dt")].map((dt) => [dt.textContent, dt.nextElementSibling?.textContent])).toEqual(
      [["Repository", "ai-native-ref"], ["Namespace", "agent-system"], ["Policies decided by", "the Repository object"]]);
  });

  it.each([
    ["declared", undefined, "declared", []],
    ["absent", undefined, "absent", []],
    ["invalid without fallback", [], "invalid", [["Configuration file invalid", "bad"]]],
    ["invalid with fallback", [{ path: ".github/agent-checks.yaml" }], "invalid (serving last valid revision)", [["Configuration file invalid", "bad"]]],
  ] as const)("shows status.config.checks %s", async (checks, lastValid, wantText, wantChips) => {
    const conds: Condition[] = checks.startsWith("invalid")
      ? [{ type: "ConfigValid", status: "False", reason: "ConfigInvalid", message: ".github/agent-checks.yaml: bad yaml" }]
      : [{ type: "ConfigValid", status: "True" }];
    const p = healthy(conds);
    p.report.repositoryStatus!.status.config = { checks: checks.startsWith("invalid") ? "invalid" : (checks as "declared" | "absent"), ...(lastValid ? { lastValid: [...lastValid] } : {}) };
    await mount(HREF, { [API]: p });
    expect(chips()).toEqual(wantChips);
    const fold = header().querySelector<HTMLDetailsElement>("details.repository-merge")!;
    const rows = [...fold.querySelectorAll("dt")].map((dt) => [dt.textContent, dt.nextElementSibling?.textContent]);
    expect(rows).toContainEqual(["Checks", wantText]);
  });
});

describe("what holds for every policy", () => {
  it("is said once per repository, folded, with its count", async () => {
    const p = healthy();
    p.report.guardrails = { protectedFiles: ["^\\.github/", "^secrets/"], maxPatchFiles: 20 };
    p.report.bindings![0].parameters.protectedFiles = ["^secrets/", "^docs/legal/"];
    p.catalogue = { repository: REPO, evaluation: { mode: "off", controlPercent: 0 }, approveToMerge: true, maintainer: true, classes: [], defaultWorkflow: "standard", defaultFrom: ".github/maku.yaml",
      profiles: { standard: { template: "solo", roles: ["implementer"], tier: "", checks: true, testFirst: false, loop: "", description: "<b>One</b> agent", offered: true, stepUp: "careful" } } };
    await mount(HREF, { [API]: p });
    const folds = [...app.querySelectorAll<HTMLDetailsElement>(".repository-policies > details")];
    expect(folds.map((d) => [d.querySelector("summary")!.textContent, d.open])).toEqual([["What the modes mean", false], ["Workflows (1)", false], ["Protected paths (3)", false],
      ["Factory guardrails", false], ["How confidence is calculated", false]]);
    expect(folds[1].querySelector("b")).toBeNull(); // a maintainer's text is text
    expect([...folds[1].children].filter((c) => c.tagName === "P").map((p) => p.textContent)).toEqual(["Default workflow: standard, from .github/maku.yaml",
      "A task whose workflow you picked asks before it moves.", "See each setting, and where it comes from"]);
    expect([...folds[1].querySelectorAll("a")].map((a) => a.getAttribute("href"))).toEqual(["/workflows"]);
    expect(folds[2].textContent).toContain("docs-links also refuses these.");
    expect([...app.querySelectorAll(".class-card")].some((c) => c.textContent!.includes("One agent") || c.textContent!.includes("^secrets/"))).toBe(false);
  });

  it("is no fold for what there is none of", async () => {
    await mount(HREF);
    expect([...app.querySelectorAll(".repository-policies > details > summary")].map((s) => s.textContent)).toEqual(["What the modes mean", "Factory guardrails", "How confidence is calculated"]);
  });
});

describe("the policies' order", () => {
  it("is the closest to going live first, and a later read moves no row", async () => {
    poll.every = 1;
    poll.times = 20;
    const p = healthy();
    p.report.classes.push({ class: "zz-new", source: "", mode: "shadow" }); // still being read
    const routes: Answers = { [API]: p };
    await mount(HREF, routes);
    const names = () => [...app.querySelectorAll(".class-card h3")].map((h) => h.textContent);
    expect(names()).toEqual(["dead-links", "docs-links", "zz-new"]);
    const ready = healthy();
    ready.report.classes[0].evidence!.eligible = false;
    ready.report.classes[0].evidence!.clean = 0;
    ready.report.classes.push({ class: "zz-new", source: "", mode: "shadow", evidence: boundPage().report.classes[0].evidence });
    routes[API] = ready;
    await vi.waitFor(() => expect(app.querySelector("#class-zz-new")!.textContent).toContain("Eligible"));
    expect(names()).toEqual(["dead-links", "docs-links", "zz-new"]);
  });
});

describe("a redraw", () => {
  // short is the page with docs-links two decisions short, its maintainer an operator too.
  const short = (): RepositoryPage => {
    const p = healthy();
    p.you.operator = true;
    p.report.classes[1].proposal = p.report.classes[0].proposal;
    return p;
  };
  const row = (name: string) => app.querySelector<HTMLElement>(`#class-${name}`)!;
  const button = (name: string, text: string) => [...row(name).querySelectorAll("button")].find((b) => b.textContent === text)!;
  const confirm = (name: string) => row(name).querySelector<HTMLButtonElement>('[data-act="confirm-box-confirm"]')!;

  it("keeps an open row open, and a half-written exception as it is", async () => {
    poll.every = 1;
    poll.times = 200;
    const p = short();
    p.report.classes.push({ class: "slow", source: "", mode: "shadow" });
    const routes: Answers = { [API]: p };
    await mount(HREF, routes);
    row("dead-links").querySelector("details")!.open = true;
    row("dead-links").querySelector<HTMLDetailsElement>(".policy-certainty")!.open = true;
    row("docs-links").querySelector("details")!.open = true;
    button("docs-links", "Ask an operator for an exception").click();
    const why = row("docs-links").querySelector<HTMLTextAreaElement>('textarea[name="justification"]')!;
    why.value = "half a reason";
    const next = short();
    next.report.classes.forEach((c) => { c.evidence!.clean = 19; });
    next.report.classes.push({ class: "slow", source: "", mode: "shadow", evidence: next.report.classes[0].evidence });
    routes[API] = next;
    await vi.waitFor(() => expect(row("dead-links").textContent).toContain("19 of 20"));
    expect(row("dead-links").querySelector("details")!.open).toBe(true);
    expect(row("dead-links").querySelector<HTMLDetailsElement>(".policy-certainty")!.open).toBe(true);
    expect(row("docs-links").querySelector("textarea")).toBe(why);
    expect(why.value).toBe("half a reason");
    // Once the form is gone the row catches up.
    row("docs-links").querySelector<HTMLButtonElement>('[data-act="confirm-box-cancel"]')!.click();
    await vi.waitFor(() => expect(row("docs-links").textContent).toContain("19 of 20"));
    expect(row("docs-links").querySelector("details")!.open).toBe(true);
  });

  it("leaves a row nothing changed for alone", async () => {
    poll.every = 1;
    poll.times = 20;
    const p = healthy();
    p.report.classes.push({ class: "slow", source: "", mode: "shadow" });
    const routes: Answers = { [API]: p };
    await mount(HREF, routes);
    const was = row("docs-links");
    const next = healthy();
    next.report.classes.push({ class: "slow", source: "", mode: "shadow", evidence: next.report.classes[0].evidence });
    routes[API] = next;
    await vi.waitFor(() => expect(row("slow").textContent).toContain("Eligible"));
    expect(row("docs-links")).toBe(was);
  });

  it("puts what a promotion answers in its own row, and keeps it there", async () => {
    const routes: Answers = { [API]: healthy(), "/api/policy/promotions": { promotion: { id: "p1", pullRequestURL: "https://github.com/Smana/ai-native-ref/pull/91" }, proposal: healthy().report.classes[0].proposal } };
    await mount(HREF, routes);
    const after = healthy();
    after.promotions = [{ id: "p1", repository: REPO, class: "dead-links", threshold: 20, requestedBy: "Smana", requestedAt: "2026-11-09T00:00:00Z", state: "pr_opened", pullRequest: 91 }];
    routes[API] = after;
    row("dead-links").querySelector("details")!.open = true;
    button("dead-links", "Promote to live").click();
    await vi.waitFor(() => expect(row("dead-links").textContent).toContain("Promotion requested by"));
    const outcome = row("dead-links").querySelector<HTMLElement>(".class-outcome")!;
    expect(outcome.querySelector("a")!.getAttribute("href")).toBe("https://github.com/Smana/ai-native-ref/pull/91");
    expect(document.activeElement).toBe(outcome);
    expect(button("dead-links", "Promote to live")).toBeUndefined();
    expect(row("dead-links").querySelector("details")!.open).toBe(true);
    expect(app.querySelectorAll(".proposal")).toHaveLength(1);
  });

  it("says in its row that an exception was asked for, then decided", async () => {
    const routes: Answers = { [API]: short(), "/api/policy/exceptions": {}, "/api/policy/exceptions/e1": {} };
    await mount(HREF, routes);
    const asked = short();
    asked.exceptions = [{ id: "e1", repository: REPO, class: "docs-links", minimum: 3, justification: "docs only", requestedBy: "Smana", requestedAt: "2026-11-09T00:00:00Z", state: "requested" }];
    routes[API] = asked;
    button("docs-links", "Ask an operator for an exception").click();
    confirm("docs-links").click();
    await vi.waitFor(() => expect(row("docs-links").querySelector(".class-outcome")!.textContent).toBe("Exception asked for. An operator decides."));
    await vi.waitFor(() => expect(button("docs-links", "Refuse")).toBeDefined());
    routes[API] = short();
    button("docs-links", "Refuse").click();
    confirm("docs-links").click();
    await vi.waitFor(() => expect(row("docs-links").querySelector(".class-outcome")!.textContent).toBe("Exception refused."));
  });

  it("says so when the page cannot be read again after an act that went through", async () => {
    const routes: Answers = { [API]: short(), "/api/policy/exceptions": {} };
    await mount(HREF, routes);
    delete routes[API];
    button("docs-links", "Ask an operator for an exception").click();
    confirm("docs-links").click();
    await vi.waitFor(() => expect(row("docs-links").querySelector(".class-outcome")!.textContent).toBe(
      "Exception asked for. An operator decides.This page could not be read again. Reload it to see the change."));
  });
});

describe("the Edit tab", () => {
  const first = () => app.querySelector(".repository-edit")!.firstElementChild!.textContent;

  it("says first that saving gives YAML to commit, above the editor", async () => {
    await mount(`${HREF}?tab=edit`);
    expect(first()).toMatch(/^Saving gives you YAML to commit\. Maku opens no pull request/);
    expect(app.querySelector(".repository-edit .binding-editor")).not.toBeNull();
  });

  it("says nothing is saved where the repository's own file decides, and links it", async () => {
    const p = healthy();
    p.report.repositoryStatus!.status.authority = "repository";
    await mount(`${HREF}?tab=edit`, { [API]: p });
    expect(first()).toBe("Nothing is saved here. The policies are in .github/maku.yaml, which decides them. Change that file with a pull request.");
    expect(app.querySelector('.repository-edit a[href="https://github.com/Smana/ai-native-ref/edit/main/.github/maku.yaml"]')).not.toBeNull();
    expect(app.querySelector(".binding-editor")).toBeNull();
  });

  it("says so too for a repository not migrated", async () => {
    const p = healthy();
    for (const k of ["repositoryObject", "repositoryManifest", "repositoryManifestPath", "repositoryStatus", "bindings"] as const) delete p.report[k];
    await mount(`${HREF}?tab=edit`, { [API]: p });
    expect(first()).toMatch(/^Nothing is saved here\. This repository is not migrated yet/);
    expect(app.querySelector(".binding-editor")).toBeNull();
  });
});
