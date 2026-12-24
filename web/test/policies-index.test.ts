// SPDX-License-Identifier: Apache-2.0

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { mountSettings, poll, type ClassReport, type Evidence, type Report } from "../src/settings";
import { ev as full } from "./bound-fixture";

const ev = (over: Partial<Evidence> = {}) => full({ clean: 4, minimum: 20, eligible: false, blockers: ["below_minimum"], ...over });
const none = () => ev({ clean: 0, shadow: { mergedUnchanged: 0, changed: 0, reverted: 0, autoMerged: 0, drill: 0, reviewers: null }, drill: "none", immature: 0, pending: 0 });
const cls = (name: string, mode = "shadow", evidence: Evidence | undefined = ev()): ClassReport => ({ class: name, source: "", mode, ...(evidence ? { evidence } : {}) });
const report = (repository: string, classes: ClassReport[], over: Partial<Report> = {}): Report => ({ repository, minimum: 20, classes, readAt: "", factory: "f", defaultBranch: "main",
  harnessProfiles: null, guardrails: {}, ...over });

type Answers = Record<string, unknown>;
function answers(routes: Answers, calls: string[] = []): typeof fetch {
  return (async (input: RequestInfo | URL) => {
    const path = String(input);
    calls.push(path);
    const v = routes[path];
    if (v === undefined) return new Response('{"error":"not_found"}', { status: 404 });
    return v instanceof Promise ? v : new Response(JSON.stringify(v), { status: 200 });
  }) as typeof fetch;
}
// site is the routes of an install with these reports; a string is a repository that cannot be read.
function site(...rs: (Report | string)[]): Answers {
  const out: Answers = { "/api/policy/repositories": { repositories: rs.map((r) => typeof r === "string" ? r : r.repository) }, "/api/policy/policies": { policies: [] } };
  for (const r of rs) {
    if (typeof r === "string") continue;
    out[`/api/policy/repositories/${r.repository}?summary=1`] = { repository: r.repository, report: r };
    out[`/api/policy/repositories/${r.repository}/decisions`] = { repository: r.repository, since: "", decisions: [] };
  }
  return out;
}

const was = { ...poll };
let app: HTMLElement;
beforeEach(() => {
  history.replaceState(null, "", "/policies");
  app = document.createElement("div");
  document.body.append(app);
  poll.times = 0;
});
afterEach(() => { Object.assign(poll, was); app.remove(); history.replaceState(null, "", "/"); });

const mount = (routes: Answers, calls?: string[]) => mountSettings(app, "/policies", answers(routes, calls));
const rows = () => [...app.querySelectorAll<HTMLElement>("table.repo-table > tbody")].filter((b) => !b.hidden);
const names = () => rows().map((b) => b.querySelector('a[href^="/policies/"]')!.textContent);
const cells = (b: HTMLElement) => [...b.querySelector("tr")!.children].map((c) => c.textContent);
const toggle = (b: HTMLElement) => b.querySelector<HTMLButtonElement>(".row-toggle")!;
const search = () => app.querySelector<HTMLInputElement>('.filter input[name="q"]')!;
const type = (text: string) => { search().value = text; search().dispatchEvent(new Event("input")); };
const status = (s: string) => app.querySelector<HTMLButtonElement>(`button[data-status="${s}"]`)!;

describe("the Policies index", () => {
  it("is one row per repository, closest to going live first, unreadable last, ties by name", async () => {
    await mount(site("o/aa-broken", report("o/live", [cls("x", "live")]), report("o/b", [cls("x")]), report("o/a", [cls("x")]),
      report("o/ready", [cls("x", "live"), cls("near", "shadow", ev({ clean: 20, eligible: true, blockers: [] }))])));
    expect(names()).toEqual(["o/ready", "o/a", "o/b", "o/live", "o/aa-broken"]);
    expect([...app.querySelectorAll("table.repo-table > thead th")].map((h) => h.textContent)).toEqual(
      ["Repository", "Policies", "Merged on its own, 30 days", "Merged after approval, 30 days", "Next step"]);
    expect(cells(rows()[0])).toEqual(["o/ready", "1 live, 1 shadow", "0", "0", "near Eligible: promote it to live"]);
    expect(cells(rows()[3])[4]).toBe("Nothing waits to go live");
    expect(rows()[4].textContent).toContain("Not readable:");
    expect(rows()[4].querySelector("tr")!.children).toHaveLength(2); // one message, never beside numbers
  });

  it("links the next step's policy to its card, and labels each cell for the phone", async () => {
    await mount(site(report("o/a", [cls("x")])));
    const tr = rows()[0].querySelector("tr")!;
    expect(tr.lastElementChild!.querySelector("a")!.getAttribute("href")).toBe("/policies/o/a#class-x");
    expect([...tr.children].map((c) => (c as HTMLElement).dataset.label)).toEqual(
      ["Repository", "Policies", "Merged on its own, 30 days", "Merged after approval, 30 days", "Next step"]);
  });

  it("opens a row to its policies: agreed, wrong calls, drill and next step", async () => {
    await mount(site(report("o/a", [cls("live-one", "live"), cls("far"), cls("near", "shadow", ev({ clean: 19, bad: 1, drill: "passed" }))])));
    const b = rows()[0];
    expect(toggle(b).getAttribute("aria-expanded")).toBe("false");
    expect(b.querySelector<HTMLElement>(".repo-policies")!.hidden).toBe(true);
    toggle(b).click();
    expect(toggle(b).getAttribute("aria-expanded")).toBe("true");
    expect(document.getElementById(toggle(b).getAttribute("aria-controls")!)?.closest("tr")?.hidden).toBe(false);
    expect([...b.querySelectorAll(".evidence-table th")].map((h) => h.textContent)).toEqual(["Policy", "Mode", "Agreed", "Wrong calls", "Rollback drill", "Next step"]);
    const inside = [...b.querySelectorAll(".evidence-table tbody tr")].map((tr) => [...tr.children].map((c) => c.textContent));
    expect(inside[0]).toEqual(["near", "Shadow", "19 of 20", "1", "Done", "Needs 1 more decision you agree with"]);
    expect(inside.map((r) => r[0])).toEqual(["near", "far", "live-one"]);
    expect(b.querySelector('.evidence-table [role="meter"]')?.getAttribute("aria-valuenow")).toBe("19");
  });

  it("folds the policies nothing was counted for, with how many", async () => {
    await mount(site(report("o/a", [cls("counted"), cls("n1", "shadow", none()), cls("n2", "shadow", none())])));
    toggle(rows()[0]).click();
    const fold = rows()[0].querySelector<HTMLDetailsElement>("details.no-evidence")!;
    expect(fold.open).toBe(false);
    expect(fold.querySelector("summary")!.textContent).toBe("No evidence yet (2)");
    expect([...fold.querySelectorAll("a")].map((a) => a.textContent)).toEqual(["n1", "n2"]);
    expect(rows()[0].querySelectorAll(".evidence-table tbody tr")).toHaveLength(1);
  });

  it("says a repository's refused binding, and never waits on GitHub for that policy", async () => {
    const r = report("o/a", [cls("docs", "shadow", undefined)], { bindings: [{ name: "docs", mode: "shadow", parameters: { name: "docs", mode: "shadow" }, accepted: false, reason: "MissingParameter" }] });
    delete r.classes[0].evidence;
    await mount(site(r));
    expect(rows()[0].querySelector('.state-pill[data-tone="warn"]')?.textContent).toBe("1 refused binding");
    toggle(rows()[0]).click();
    expect(rows()[0].textContent).toContain("Refused binding docs: MissingParameter.");
    expect(rows()[0].querySelector(".evidence-table")!.textContent).toContain("Binding refused");
    expect(app.querySelector<HTMLElement>(".evidence-age")!.hidden).toBe(true);
  });

  it("shows a dash for the counts an older factory cannot give", async () => {
    const routes = site(report("o/a", [cls("x")]));
    delete routes["/api/policy/repositories/o/a/decisions"];
    await mount(routes);
    expect(cells(rows()[0]).slice(2, 4)).toEqual(["-", "-"]);
  });

  it("says so when no repository can be read", async () => {
    await mount(site());
    expect(app.querySelector("main")!.textContent).toBe("No repository you can read is configured.");
  });
});

describe("the index's filters", () => {
  const three = () => site(report("o/docs", [cls("links"), cls("typo", "live")]), report("o/web", [cls("deps", "shadow", ev({ clean: 20, eligible: true, blockers: [] }))], { repositoryObject: "website" }), "o/broken");

  it("by status shows only the policies in it, their rows open, and keeps it in the address", async () => {
    await mount(three());
    status("eligible").click();
    expect(names()).toEqual(["o/web"]);
    expect(rows()[0].querySelectorAll(".evidence-table tbody tr")).toHaveLength(1);
    expect(location.search).toBe("?status=eligible");
    expect(app.querySelector(".filter-count")!.textContent).toBe("1 of 3 repositories");
    status("live").click();
    expect(names()).toEqual(["o/docs"]);
    expect(rows()[0].querySelector(".evidence-table tbody")!.textContent).not.toContain("links");
    status("shadow").click();
    expect(names()).toEqual(["o/web", "o/docs"]);
    status("all").click();
    expect(names()).toHaveLength(3);
    expect(location.search).toBe("");
    expect(rows().every((b) => !toggle(b) || toggle(b).getAttribute("aria-expanded") === "false")).toBe(true);
  });

  it("searches repository, Repository object and policy names, and opens a row found by its policy", async () => {
    await mount(three());
    type("website");
    expect(names()).toEqual(["o/web"]);
    expect(toggle(rows()[0]).getAttribute("aria-expanded")).toBe("false");
    type("typo");
    expect(names()).toEqual(["o/docs"]);
    expect(toggle(rows()[0]).getAttribute("aria-expanded")).toBe("true");
    expect(rows()[0].querySelectorAll(".evidence-table tbody tr")).toHaveLength(1);
    expect(location.search).toBe("?q=typo");
  });

  it("says when nothing matches, and clears both choices", async () => {
    await mount(three());
    status("live").click();
    type("deps");
    expect(names()).toEqual([]);
    const empty = app.querySelector<HTMLElement>(".filter-empty")!;
    expect(empty.hidden).toBe(false);
    empty.querySelector("button")!.click();
    expect(names()).toHaveLength(3);
    expect(location.search).toBe("");
  });

  it("start from the address, the old Evidence one included", async () => {
    history.replaceState(null, "", "/policies/evidence?status=live&q=o%2Fdocs");
    await mountSettings(app, "/policies/evidence", answers(three()));
    expect(location.pathname + location.search).toBe("/policies?status=live&q=o%2Fdocs");
    expect(names()).toEqual(["o/docs"]);
    expect(status("live").getAttribute("aria-pressed")).toBe("true");
  });
});

describe("rows fill in one by one", () => {
  it("shows a fast repository while a slow one is read, at most four reports at a time", async () => {
    const routes = site(...["a", "b", "c", "d", "e"].map((n) => report(`o/${n}`, [cls("x")])));
    let answer!: (r: Response) => void;
    const slow = routes["/api/policy/repositories/o/a?summary=1"];
    routes["/api/policy/repositories/o/a?summary=1"] = new Promise<Response>((res) => { answer = res; });
    const calls: string[] = [];
    const done = mount(routes, calls);
    await vi.waitFor(() => expect(names()).toEqual(["o/b", "o/c", "o/d", "o/e", "o/a"]));
    await vi.waitFor(() => expect(cells(rows()[0])[4]).toContain("Needs 16 more"));
    expect(cells(rows()[4])[4]).toBe("\u2026");
    answer(new Response(JSON.stringify(slow), { status: 200 }));
    await done;
    expect(names()).toEqual(["o/a", "o/b", "o/c", "o/d", "o/e"]);
    expect(calls.filter((c) => c.includes("/o/a"))[0]).toContain("?summary=1");
  });

  it("asks for four reports before the first one answers", async () => {
    const routes = site(...["a", "b", "c", "d", "e"].map((n) => report(`o/${n}`, [cls("x")])));
    for (const k of Object.keys(routes)) if (k.includes("summary")) routes[k] = new Promise<Response>(() => {});
    const calls: string[] = [];
    void mount(routes, calls);
    await vi.waitFor(() => expect(calls.filter((c) => c.includes("summary"))).toHaveLength(4));
    await new Promise((r) => setTimeout(r, 5));
    expect(calls.filter((c) => c.includes("summary"))).toHaveLength(4);
  });

  it("draws a row before its decision counts, then fills them and leaves an open row open", async () => {
    const routes = site(report("o/a", [cls("x")]));
    let answer!: (r: Response) => void;
    routes["/api/policy/repositories/o/a/decisions"] = new Promise<Response>((res) => { answer = res; });
    const done = mount(routes);
    await vi.waitFor(() => expect(cells(rows()[0])).toEqual(["o/a", "0 live, 1 shadow", "\u2026", "\u2026", "x Needs 16 more decisions you agree with"]));
    toggle(rows()[0]).click();
    toggle(rows()[0]).focus();
    const d = (pullRequest: number, reason: string) => ({ at: new Date().toISOString(), pullRequest, head: "a", outcome: "merged", policy: "x", reason, rows: { counted: false, files: 0, maxFiles: 0, lines: 0, maxLines: 0 }, commentURL: "" });
    answer(new Response(JSON.stringify({ repository: "o/a", since: "", decisions: [d(1, "clean"), d(2, "clean"), d(3, "maintainer_approved")] })));
    await done;
    expect(cells(rows()[0]).slice(2, 4)).toEqual(["2", "1"]);
    expect(toggle(rows()[0]).getAttribute("aria-expanded")).toBe("true");
    expect(document.activeElement).toBe(toggle(rows()[0]));
  });

  it("does not move a row the reader opened", async () => {
    poll.every = 1;
    poll.times = 20;
    const cold = report("o/b", [cls("x")]);
    delete cold.classes[0].evidence;
    const routes = site(report("o/a", [cls("x")]), cold);
    await mount(routes);
    expect(app.querySelector(".evidence-age")!.textContent).toBe("Reading evidence for 1 repository\u2026");
    expect(names()).toEqual(["o/a", "o/b"]);
    toggle(rows()[1]).click();
    routes["/api/policy/repositories/o/b?summary=1"] = { report: report("o/b", [cls("x", "shadow", ev({ clean: 20, eligible: true, blockers: [] }))]) };
    await vi.waitFor(() => expect(cells(rows()[1])[4]).toContain("Eligible"));
    expect(names()).toEqual(["o/a", "o/b"]);
    expect(rows()[1].querySelector(".evidence-table")!.textContent).toContain("Eligible");
    await vi.waitFor(() => expect(app.querySelector<HTMLElement>(".evidence-age")!.hidden).toBe(true));
  });

  it("says when the evidence is still being read after the last ask, and why a read failed", async () => {
    poll.every = 1;
    poll.times = 2;
    const cold = report("o/b", [cls("x")], { evidenceError: "rate_limited" });
    delete cold.classes[0].evidence;
    await mount(site(cold));
    await vi.waitFor(() => expect(app.querySelector(".evidence-age")!.textContent).toBe("Evidence is still updating. Reload to check again."));
    toggle(rows()[0]).click();
    expect(rows()[0].querySelector(".evidence-error")!.textContent).toBe("The last evidence read failed: GitHub refused more reads for now.");
  });

  it("keeps the link of a repository it cannot read, and Retry fills its row", async () => {
    const routes = site("o/a");
    await mount(routes);
    expect(names()).toEqual(["o/a"]);
    Object.assign(routes, site(report("o/a", [cls("x")])));
    rows()[0].querySelector<HTMLButtonElement>('[data-act="retry"]')!.click();
    await vi.waitFor(() => expect(cells(rows()[0])[1]).toBe("0 live, 1 shadow"));
  });
});
