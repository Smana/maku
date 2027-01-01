// SPDX-License-Identifier: Apache-2.0

import { afterEach, describe, expect, it, vi } from "vitest";
import { mountProject, mountProjects, progressWords, projectRoute, staleWords, type ProjectMember, type ProjectRelease, type ProjectRow, type ProjectView } from "../src/projects";

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });

// fake answers each path with a fresh Response, /api/install with the projects capability, and
// anything else with a 404. seen collects the paths asked.
function fake(routes: Record<string, () => Response>, seen: string[] = []): typeof fetch {
  return ((input: RequestInfo | URL) => {
    const url = String(input);
    seen.push(url);
    if (url === "/api/install") return Promise.resolve(json({ unsafe: [], capabilities: { projects: true } }));
    return Promise.resolve(routes[url]?.() ?? new Response("", { status: 404 }));
  }) as typeof fetch;
}

// A refresh control whose timers fire by hand: fires.at(-1)!() runs the next refresh.
function manual() {
  const fires: (() => void)[] = [];
  return { fires, refresh: { clock: { now: () => 0, set: (f: () => void) => fires.push(f), clear: () => {} }, store: localStorage } };
}

const row = (over: Partial<ProjectRow> = {}): ProjectRow => ({
  id: "k3f7a2qz", title: "SSO for tenants", url: "https://github.com/acme/platform/issues/412", repository: "acme/platform",
  issue: 412, state: "open", repositories: 2, progress: { done: 4, total: 6 }, needsYou: 1, open: 2, ...over,
});

const member = (issue: number, title: string, over: Partial<ProjectMember> = {}): ProjectMember => {
  const repository = over.repository ?? "acme/platform";
  return { repository, issue, title, url: `https://github.com/${repository}/issues/${issue}`, state: "open", needsYou: false, costMicroUSD: 0,
    status: { kind: "not-started", icon: "○", text: "Not started" }, reason: "not_started", ...over };
};
const merged = (issue: number, pr: number, costMicroUSD = 0) => member(issue, `Part ${issue}`,
  { state: "closed", reason: "done", status: { kind: "done", icon: "✓", text: `Merged in #${pr}` }, costMicroUSD, room: `h2k9x4m${issue % 7 + 2}` });

const view = (over: Partial<ProjectView> = {}): ProjectView => ({
  schema: "project/v1", id: "k3f7a2qz", title: "SSO for tenants", url: "https://github.com/acme/platform/issues/412",
  repository: "acme/platform", issue: 412, state: "open", observedAt: "2026-12-16T10:02:11Z",
  progress: { done: 1, total: 5 }, needsYou: 1, costMicroUSD: 8420000, restricted: 0, unserved: 0, truncated: 0,
  steps: [
    { number: 1, state: "done", members: [merged(413, 420, 3_100_000)] },
    { number: 2, state: "now", members: [
      member(414, "<b>Docs</b>", { room: "c3k9x4md", author: "alice", needsYou: true, waitedBy: 2, reason: "needs_you", costMicroUSD: 2_310_000,
        status: { kind: "waiting-pr", icon: "⏳", text: "Waiting — review and approve PR #421" },
        need: { room: "c3k9x4md", kind: "merge", id: "421", label: "Review", text: "Approve pull request #421" },
        pullRequests: [
          { repository: "acme/platform", number: 421, state: "open", url: "https://github.com/acme/platform/pull/421" },
          { repository: "acme/web", number: 77, state: "merged", url: "https://github.com/acme/web/pull/77" },
        ] }),
      member(9, "Tenant picker", { repository: "acme/web", room: "d4k7x4me", reason: "running", status: { kind: "running", icon: "●", text: "Running — implementer, 12 min" } }),
    ] },
    { number: 3, state: "later", members: [
      member(415, "Audit events", { reason: "blocked", status: { kind: "waiting", icon: "⏳", text: "Waits for #414 and web#9" } }),
      member(10, "Billing export", { repository: "octo/billing", project: "n5h7c4sb", reason: "nested", status: { kind: "not-started", icon: "○", text: "A project of its own" } }),
    ] },
  ],
  ...over,
});
const text = (e: Element | null | undefined) => e?.textContent?.replace(/\s+/g, " ").trim();
const cardOf = (app: HTMLElement, name: string) => app.querySelector<HTMLElement>(`.project-card[data-keep="${name}"]`)!;

const NOW = Date.parse("2026-12-16T10:03:00Z"); // 49 s after the fixture's observedAt

async function page(answer: ProjectView | (() => Response), now = NOW, refresh = {}): Promise<HTMLElement> {
  const app = document.createElement("div");
  const route = typeof answer === "function" ? answer : () => json(answer);
  await mountProject(app, "k3f7a2qz", fake({ "/api/projects/k3f7a2qz": route }), undefined, refresh, () => now);
  return app;
}

afterEach(() => {
  history.replaceState(null, "", "/");
  document.querySelector(".skip-link")?.remove();
});

describe("progressWords", () => {
  it("says done of total", () => {
    expect(progressWords({ done: 4, total: 6 })).toBe("4 of 6");
  });
});

describe("mountProjects", () => {
  it("lists each project with its repositories, progress, needs-you and open count", async () => {
    history.replaceState(null, "", "/projects");
    const app = document.createElement("div");
    const seen: string[] = [];
    const rows = [row(), row({ id: "m4g7b3ra", title: "<img src=x onerror=alert(1)>", issue: 300, needsYou: 0 }), row({ id: "p5h8c4sb", title: "Billing", issue: 500, needsYou: 2 })];
    await mountProjects(app, fake({ "/api/projects": () => json(rows) }, seen));
    expect(app.querySelector("h1")?.textContent).toBe("Projects");
    expect(app.querySelector('nav.primary-nav a[aria-current="page"]')?.textContent).toBe("Projects");
    expect(document.title).toBe("Projects · Maku");
    const table = app.querySelector("table.project-index")!;
    expect(table.getAttribute("aria-label")).toBe("Projects");
    expect([...table.querySelectorAll("thead th")].map((th) => th.textContent)).toEqual(["Project", "Repositories", "Progress", "Needs you", "Open"]);
    const trs = [...table.querySelectorAll("tbody tr")];
    expect(trs).toHaveLength(3);
    const link = trs[0].querySelector<HTMLAnchorElement>("a.task-link")!;
    expect([link.getAttribute("href"), link.textContent]).toEqual(["/projects/k3f7a2qz", "SSO for tenants"]);
    expect(trs[0].querySelector(".project-issue")?.textContent).toBe("acme/platform#412");
    expect([...trs[0].querySelectorAll("td")].slice(1).map((td) => td.textContent)).toEqual(["2", "4 of 6", "1 needs you", "2"]);
    const pill0 = trs[0].querySelector<HTMLElement>(".needs-pill")!;
    expect([pill0.textContent, pill0.title, pill0.querySelector(".sr-only")?.textContent]).toEqual(["1 needs you", "1 needs you", " needs you"]);
    const pill2 = trs[2].querySelector<HTMLElement>(".needs-pill")!;
    expect([pill2.textContent, pill2.title, pill2.querySelector(".sr-only")?.textContent]).toEqual(["2 need you", "2 need you", " need you"]);
    // A phone stacks the cells: each after the name carries its column's word.
    expect([...trs[0].querySelectorAll<HTMLElement>("td")].map((td) => td.dataset.label)).toEqual([undefined, "Repositories", "Progress", "Needs you", "Open"]);
    expect(trs[1].querySelector(".needs-pill")).toBeNull();
    // A title is GitHub's text, never markup.
    expect(trs[1].querySelector("a.task-link")?.textContent).toBe("<img src=x onerror=alert(1)>");
    expect(app.querySelector("tbody img")).toBeNull();
    expect(seen).toContain("/api/projects");
  });

  it("binds the Closed toggle to ?closed=1", async () => {
    history.replaceState(null, "", "/projects?closed=1");
    const app = document.createElement("div");
    const seen: string[] = [];
    const get = fake({ "/api/projects?closed=1": () => json([row({ state: "closed" })]), "/api/projects": () => json([]) }, seen);
    await mountProjects(app, get);
    const box = app.querySelector<HTMLInputElement>('input[name="closed"]')!;
    expect(box.checked).toBe(true);
    expect(seen).toContain("/api/projects?closed=1");
    expect(app.querySelector("tbody .chip")?.textContent).toBe("Closed");
    box.click();
    await vi.waitFor(() => expect(app.querySelector(".empty-state h2")?.textContent).toBe("No open projects"));
    expect(location.search).toBe("");
    expect(seen.filter((u) => u.startsWith("/api/projects")).at(-1)).toBe("/api/projects");
    box.click();
    await vi.waitFor(() => expect(app.querySelectorAll("tbody a.task-link")).toHaveLength(1));
    expect(location.search).toBe("?closed=1");
  });

  it("says why when there is none, with or without the closed ones", async () => {
    for (const [search, path, want] of [
      ["", "/api/projects", "No open projects"],
      ["?closed=1", "/api/projects?closed=1", "No projects yet"],
    ] as const) {
      history.replaceState(null, "", `/projects${search}`);
      const app = document.createElement("div");
      await mountProjects(app, fake({ [path]: () => json([]) }));
      expect(app.querySelector(".empty-state h2")!.textContent).toBe(want);
      expect(app.querySelector(".empty-state")!.textContent).toContain("Put the project label on a GitHub issue");
      expect(app.querySelector(".empty-state .copy")).toBeNull(); // an older factory does not name it
      expect(app.querySelector<HTMLElement>("table.project-index")!.hidden).toBe(true);
      expect(app.querySelector<HTMLElement>(".list-tools .refresh")!.hidden).toBe(true);
      expect(app.querySelector<HTMLInputElement>('input[name="closed"]')!.closest("[hidden]")).toBeNull();
    }
  });

  it("gives the label to copy, and the table back once there is a project", async () => {
    history.replaceState(null, "", "/projects");
    const app = document.createElement("div");
    const m = manual();
    let rows: ProjectRow[] = [];
    const base = fake({ "/api/projects": () => json(rows) });
    const get = ((u: string) => (u === "/api/install" ? Promise.resolve(json({ capabilities: { projects: true }, environment: { factory: { reachable: true, projectsLabel: "maku:project" } } })) : base(u))) as unknown as typeof fetch;
    await mountProjects(app, get, undefined, m.refresh);
    await vi.waitFor(() => expect(app.querySelector(".empty-state code")?.textContent).toBe("maku:project"));
    expect(app.querySelector(".empty-state .copy")?.textContent).toBe("Copy the label");
    rows = [row()];
    m.fires.at(-1)!();
    await vi.waitFor(() => expect(app.querySelector<HTMLElement>("table.project-index")!.hidden).toBe(false));
    expect(app.querySelector(".empty-state")).toBeNull();
    expect(app.querySelector<HTMLElement>(".list-tools .refresh")!.hidden).toBe(false);
  });

  it("says why when the list cannot be read, and recovers on Retry", async () => {
    history.replaceState(null, "", "/projects");
    const app = document.createElement("div");
    const m = manual();
    let down = true;
    await mountProjects(app, fake({ "/api/projects": () => (down ? new Response("", { status: 503 }) : json([row()])) }), undefined, m.refresh);
    expect(app.querySelector(".fetch-error .notice")?.textContent).toBe("The project list is unavailable (503).");
    down = false;
    app.querySelector<HTMLButtonElement>('[data-act="retry"]')!.click();
    await vi.waitFor(() => expect(app.querySelectorAll("tbody a.task-link")).toHaveLength(1));
    expect(app.querySelector(".notice")?.textContent).toBe("");
  });

  it("shows a loading skeleton while the project list is in flight, then removes it", async () => {
    history.replaceState(null, "", "/projects");
    let answer = (_: Response) => {};
    const get = ((url: string) => String(url).startsWith("/api/projects")
      ? new Promise<Response>((r) => { answer = r; })
      : Promise.resolve(json({ unsafe: [], capabilities: { projects: true } }))) as unknown as typeof fetch;
    const app = document.createElement("div");
    const mounted = mountProjects(app, get);
    expect(app.querySelector('main .skeleton[aria-label="Loading projects…"]')).not.toBeNull();
    expect(app.querySelector<HTMLElement>("table.project-index")!.hidden).toBe(true);
    answer(json([row()]));
    await mounted;
    expect(app.querySelector("main .skeleton")).toBeNull();
    expect(app.querySelector<HTMLElement>("table.project-index")!.hidden).toBe(false);
    expect(app.querySelectorAll("tbody tr")).toHaveLength(1);
  });

  it("says a failed fetch in words, never a blank page", async () => {
    history.replaceState(null, "", "/projects");
    const app = document.createElement("div");
    await mountProjects(app, (() => Promise.reject(new TypeError("Failed to fetch"))) as typeof fetch);
    expect(app.querySelector("main .skeleton")).toBeNull();
    expect(app.querySelector(".fetch-error .notice")?.textContent).toBe("The project list is unavailable: Failed to fetch");
    expect(app.querySelector("h1")?.textContent).toBe("Projects");
  });
});

describe("projectRoute", () => {
  it("names the index, a project, and nothing else", () => {
    expect(projectRoute("/projects")).toEqual({});
    expect(projectRoute("/projects/k3f7a2qz")).toEqual({ id: "k3f7a2qz" });
    expect(projectRoute("/projects/NOPE")).toEqual({ id: "NOPE" }); // the page says there is no such project
    expect(projectRoute("/projects/k3f7a2qz/more")).toBeNull();
    expect(projectRoute("/")).toBeNull();
    expect(projectRoute("/r/k3f7a2qz")).toBeNull();
  });
});

describe("staleWords", () => {
  it("speaks only when the data is older than three poll periods, or was never synced", () => {
    const at = "2026-12-16T10:02:11Z";
    expect(staleWords(at, Date.parse(at) + 180_000)).toBe("");
    expect(staleWords(at, Date.parse(at) + 300_000)).toBe("The factory has stopped refreshing this project: what follows may be out of date.");
    expect(staleWords(undefined, NOW)).toBe("The factory has not synced this project yet.");
    expect(staleWords("not a date", NOW)).toBe("");
  });
});

describe("mountProject", () => {
  it("mounts on the shell with a breadcrumb back to the index", async () => {
    const app = await page(view());
    expect(app.querySelector("h1")?.textContent).toBe("SSO for tenants");
    expect(app.querySelector('nav.primary-nav a[aria-current="page"]')?.textContent).toBe("Projects");
    const crumb = app.querySelector(".page-header > .breadcrumb")!;
    expect(crumb.querySelector("a")?.getAttribute("href")).toBe("/projects");
    const current = crumb.querySelector('[aria-current="page"]')!;
    expect(current.textContent).toBe("SSO for tenants");
    expect(current.classList.contains("crumb-current")).toBe(true);
    expect(current.classList.contains("crumb-dup")).toBe(true);
    expect(document.title).toBe("SSO for tenants · Maku");
  });

  it("heads the page with progress, what needs you, the cost and the umbrella issue", async () => {
    const app = await page(view());
    const line = app.querySelector(".project-summary")!;
    expect(line.querySelector(".project-progress")?.textContent).toBe("1 of 5 done");
    expect(line.querySelector(".needs-pill")?.textContent).toBe("1 needs you");
    expect(line.querySelector(".project-cost")?.textContent).toBe("Cost $8.42");
    const umbrella = line.querySelector<HTMLAnchorElement>(".project-umbrella a")!;
    expect([umbrella.textContent, umbrella.getAttribute("href")]).toEqual(["acme/platform#412 ↗", "https://github.com/acme/platform/issues/412"]);
    expect(app.querySelector(".project-stale")?.textContent).toBe("");
    const two = await page(view({ needsYou: 2, costMicroUSD: undefined, state: "closed" }));
    expect(two.querySelector(".project-summary .needs-pill")?.textContent).toBe("2 need you");
    expect(two.querySelector(".project-cost")).toBeNull();
    expect(two.querySelector(".project-summary .chip")?.textContent).toBe("Closed");
  });

  it("reads by step: what is finished on one line, what runs now, then what comes later", async () => {
    const app = await page(view());
    const steps = [...app.querySelectorAll<HTMLElement>("ol.project-steps > li")];
    expect(steps.map((s) => [s.dataset.state, text(s.querySelector("h2")), s.getAttribute("aria-current")])).toEqual([
      ["done", "Step 1 · done", null], ["now", "Step 2 · now", "step"], ["later", "Step 3", null]]);
    // The mark repeats the heading for the eye: a check, then the numbers.
    expect(steps.map((s) => [s.querySelector(".project-mark")?.getAttribute("aria-hidden"), text(s.querySelector(".project-mark"))])).toEqual([["true", ""], ["true", "2"], ["true", "3"]]);
    expect(text(steps[0].querySelector(".project-finished"))).toBe("platform#413 ↗ Part 413 Merged in #420 · $3.10");
    expect(steps[0].querySelector(".project-card")).toBeNull();
    expect(steps[1].querySelectorAll(".project-card")).toHaveLength(2);
  });

  it("puts what needs you on top, with the act and the card it leads to", async () => {
    const app = await page(view());
    const list = app.querySelector(".project-needs")!;
    expect(list.getAttribute("aria-label")).toBe("Needs you");
    expect(list.compareDocumentPosition(app.querySelector(".project-steps")!)).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
    expect(text(list.querySelector(".project-need-ask"))).toBe("Approve pull request #421");
    expect(text(list.querySelector(".project-need-why"))).toBe("platform#414 <b>Docs</b> · 2 issues wait for it"); // GitHub's text, never markup
    const act = list.querySelector<HTMLAnchorElement>("a")!;
    expect([act.textContent, act.getAttribute("href"), act.getAttribute("aria-label")]).toEqual(["Review", "/r/c3k9x4md#needs-title", "Review: <b>Docs</b>"]);
    const none = await page(view({ needsYou: 0, steps: view().steps.slice(2) }));
    expect(none.querySelector(".project-needs")).toBeNull();
  });

  it("gives a card its issue, its title to the task, where it stands, who asked and its pull requests", async () => {
    const card = cardOf(await page(view()), "acme/platform#414");
    expect(card.dataset.reason).toBe("needs_you");
    const issue = card.querySelector<HTMLAnchorElement>("a.project-ref")!;
    expect([issue.textContent, issue.getAttribute("href"), issue.target]).toEqual(["platform#414 ↗", "https://github.com/acme/platform/issues/414", "_blank"]);
    const task = card.querySelector<HTMLAnchorElement>("a.task-link")!;
    expect([task.textContent, task.getAttribute("href")]).toEqual(["<b>Docs</b>", "/r/c3k9x4md"]);
    expect(text(card.querySelector(".project-card-cost"))).toBe("$2.31");
    expect(text(card.querySelector(".row-status-words"))).toBe("Waiting — review and approve PR #421");
    expect(text(card.querySelector(".chip-author"))).toBe("by @alice");
    expect([...card.querySelectorAll(".pr-link")].map((p) => [text(p.querySelector("a")), p.querySelector("a")?.getAttribute("href"), text(p.querySelector(".pr-state"))])).toEqual([
      ["#421 ↗", "https://github.com/acme/platform/pull/421", "open"], ["web#77 ↗", "https://github.com/acme/web/pull/77", "merged"]]);
  });

  it("says why an issue waits, and links one without a task to GitHub alone", async () => {
    const card = cardOf(await page(view()), "acme/platform#415");
    expect([card.dataset.reason, text(card.querySelector(".row-status-words"))]).toEqual(["blocked", "Waits for #414 and web#9"]);
    expect(card.querySelector(".icon-hourglass")).not.toBeNull();
    expect(text(card.querySelector(".project-title"))).toBe("Audit events");
    expect([...card.querySelectorAll("a")].map((a) => a.getAttribute("href"))).toEqual(["https://github.com/acme/platform/issues/415"]);
    expect(card.querySelector(".project-card-cost, .project-card-more")).toBeNull();
  });

  const release = (state: ProjectRelease["state"], title: string, words: string, over: Partial<ProjectRelease> = {}): ProjectRelease =>
    ({ repository: "acme/platform", state, title, text: words, ...over });
  const between = (...releases: ProjectRelease[]) => view({ steps: [view().steps[1], { number: 3, state: "later", releases, members: [
    member(10, "Use it", { repository: "acme/web", reason: "release", status: { kind: "waiting", icon: "⏳", text: "Waits for a platform release" } })] }] });

  it("puts a release between what it gathers and what waits for it, with how far it is", async () => {
    const app = await page(between(release("waiting", "You release platform", "once #414 is merged.", { waitedBy: 1 })));
    const items = [...app.querySelectorAll<HTMLElement>("ol.project-steps > li")];
    expect(items.map((li) => li.dataset.keep)).toEqual(["step 2", "release acme/platform 3", "step 3"]);
    expect(text(items[1])).toBe("You release platform once #414 is merged.");
    expect(items[1].querySelector("strong")?.textContent).toBe("You release platform");
    expect([items[1].getAttribute("aria-current"), items[1].dataset.asks]).toEqual([null, "false"]);
    const card = cardOf(app, "acme/web#10");
    expect([card.dataset.reason, text(card.querySelector(".row-status-words"))]).toEqual(["release", "Waits for a platform release"]);
    expect(card.querySelector(".icon-hourglass")).not.toBeNull();
    expect(app.querySelectorAll(".project-need")).toHaveLength(1); // the issue's alone: nothing is to be released yet
  });

  it("marks a release by how far it is, beside the words that say it", async () => {
    const app = await page(between(
      release("waiting", "platform needs a release", "now that #414 is merged."), release("unseen", "lib needs a release", "now that #2 is merged."),
      release("running", "platform v1", "is tagged, and its checks are running."), release("passed", "platform v1", "passed its checks."),
      release("failed", "platform v1: <img src=x> failed.", "It needs a rerun or another tag."), release("done", "platform v1", "is out")));
    const marks = [...app.querySelectorAll<HTMLElement>(".project-release")].map((li) => {
      const mark = li.querySelector(".project-mark")!;
      return [li.dataset.state, mark.getAttribute("aria-hidden"), mark.querySelector("svg")?.getAttribute("class")];
    });
    expect(marks).toEqual([["waiting", "true", "icon icon-tag"], ["unseen", "true", "icon icon-tag"], ["running", "true", "icon icon-tag"],
      ["passed", "true", "icon icon-tag"], ["failed", "true", "icon icon-x"], ["done", "true", "icon icon-check"]]);
    expect(app.querySelector(".project-steps img")).toBeNull();
    expect(text(app.querySelector('.project-release[data-state="done"]'))).toBe("platform v1 ↗ is out");
  });

  it("makes a version's name the link to what GitHub ran for it, in the steps and on top", async () => {
    const runs = (repository: string, tag: string) => `https://github.com/${repository}/actions?query=branch%3A${tag}`;
    const elsewhere = { repository: "octo/lib" };
    const app = await page(between(
      release("waiting", "You release platform", "now that #414 is merged.", { need: "Release platform" }), release("unseen", "platform needs a release", "now that #2 is merged."),
      release("running", "platform v1", "is tagged, and its checks are running."), release("passed", "octo/lib v1", "passed its checks.", elsewhere),
      release("failed", "platform v1-rc.1: a, b and v2: c failed.", "Rerun it, or push another tag.", { need: "platform v1-rc.1: a, b and v2: c failed" }),
      release("done", "octo/lib v1, v2 and v3&x=#<img>", "are out", elsewhere),
      release("running", "Unexpected title without prefix", "is tagged.")));
    const links = (at: string) => [...app.querySelectorAll<HTMLElement>(at)].map((li) => [text(li), ...[...li.querySelectorAll("a")].map((a) => a.getAttribute("href"))]);
    expect(links(".project-release strong")).toEqual([["You release platform"], ["platform needs a release"],
      ["platform v1 ↗", runs("acme/platform", "v1")], ["octo/lib v1 ↗", runs("octo/lib", "v1")],
      ["platform v1-rc.1 ↗: a, b and v2: c failed.", runs("acme/platform", "v1-rc.1")],
      ["octo/lib v1 ↗, v2 ↗ and v3&x=#<img> ↗", runs("octo/lib", "v1"), runs("octo/lib", "v2"), runs("octo/lib", "v3%26x%3D%23%3Cimg%3E")],
      ["Unexpected title without prefix"]]);
    expect(links(".project-need-ask").slice(1)).toEqual([["Release platform"], ["platform v1-rc.1 ↗: a, b and v2: c failed", runs("acme/platform", "v1-rc.1")]]);
    expect(app.querySelector<HTMLAnchorElement>(".project-release a")?.getAttribute("aria-label")).toBe("v1 (opens in a new tab)");
    expect(app.querySelector(".project img")).toBeNull();
  });

  it("asks for a release on top, in the steps' order, with nothing to press: it is made outside Maku", async () => {
    const due = release("waiting", "You release platform", "now that #414 is merged.", { waitedBy: 2, need: "Release platform" });
    const app = await page(between(due, release("failed", "lib v2: cli failed.", "Rerun it, or push another tag.", { repository: "acme/lib", need: "lib v2: cli failed" })));
    const needs = [...app.querySelectorAll<HTMLElement>(".project-needs > li")];
    expect(needs.map((li) => [li.dataset.keep, text(li)])).toEqual([
      ["need acme/platform#414", "Approve pull request #421platform#414 <b>Docs</b> · 2 issues wait for itReview"],
      ["need release acme/platform 3", "Release platform2 issues wait for it"], ["need release acme/lib 3", "lib v2 ↗: cli failed"]]);
    expect(needs.slice(1).flatMap((li) => [...li.querySelectorAll("button, a.primary")])).toEqual([]);
    expect([...app.querySelectorAll<HTMLElement>(".project-release")].map((li) => li.dataset.asks)).toEqual(["true", "true"]);
  });

  it("links a member that is itself a project to that project, and names another owner's in full", async () => {
    const card = cardOf(await page(view()), "octo/billing#10");
    expect(card.querySelector("a.task-link")?.getAttribute("href")).toBe("/projects/n5h7c4sb");
    expect(text(card.querySelector(".project-ref"))).toBe("octo/billing#10 ↗");
  });

  it("folds several finished issues, in a finished step and below the cards of one with work left", async () => {
    const app = await page(view({ steps: [
      { number: 1, state: "done", members: [merged(413, 420, 3_100_000), merged(414, 421, 1_000_000), merged(416, 422)] },
      { number: 2, state: "now", members: [member(415, "Audit events"), merged(417, 423), merged(418, 424)] },
      { number: 3, state: "done", members: [merged(425, 426), member(427, "Old docs",
        { state: "closed", reason: "dropped", status: { kind: "stopped", icon: "■", text: "Closed as not planned" } })] }] }));
    const folds = [...app.querySelectorAll<HTMLDetailsElement>("details.project-fold")];
    expect(folds.map((d) => [d.open, text(d.querySelector("summary")), d.querySelectorAll(".project-finished").length])).toEqual([
      [false, "3 issues done · $4.10", 3], [false, "2 issues done", 2], [false, "2 issues closed", 2]]);
    const last = app.querySelectorAll(".project-step")[1];
    expect(last.querySelector(".project-cards")!.compareDocumentPosition(folds[1])).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
  });

  it("counts in each step the issues the viewer cannot see", async () => {
    const app = await page(view({ steps: [{ number: 1, state: "now", members: [], restricted: 1 }, { number: 2, state: "later", members: [member(415, "Audit events")], restricted: 2 }] }));
    expect([...app.querySelectorAll(".project-step")].map((s) => text(s.querySelector(".project-unread")))).toEqual(["1 issue you can't see", "2 issues you can't see"]);
    expect(app.querySelectorAll(".project-cards")).toHaveLength(1);
  });

  it("counts below the steps what is not listed, in singular and plural", async () => {
    for (const [counts, want] of [
      [{ restricted: 0, unserved: 0, truncated: 0 }, null],
      [{ restricted: 1, unserved: 0, truncated: 0 }, "1 member you cannot see (the cost total is withheld)"],
      [{ restricted: 0, unserved: 1, truncated: 1 }, "1 member in a repository this factory does not serve · 1 member beyond the 100 shown"],
      [{ restricted: 2, unserved: 3, truncated: 4 },
        "2 members you cannot see (the cost total is withheld) · 3 members in repositories this factory does not serve · 4 members beyond the 100 shown"],
    ] as const) {
      const app = await page(view(counts));
      expect(app.querySelector(".project-footer")?.textContent ?? null).toBe(want);
    }
  });

  it("says so when the data is old, and when no member is visible", async () => {
    const old = await page(view(), Date.parse("2026-12-16T10:07:11Z"));
    expect(old.querySelector(".project-stale")?.textContent).toBe("The factory has stopped refreshing this project: what follows may be out of date.");
    expect(old.querySelector(".project-synced")?.textContent).toBe("Last synced 5 min ago");
    expect(old.querySelector(".project-stale")?.getAttribute("role")).toBe("status");
    const empty = await page(view({ steps: [], progress: { done: 0, total: 0 }, needsYou: 0 }));
    expect(empty.querySelector(".project-empty")?.textContent).toMatch(/^No members you can see yet/);
    expect(empty.querySelector(".project-steps")).toBeNull();
  });

  it("draws the page's shell before the project is read", async () => {
    let answer = (_: Response) => {};
    const get = ((url: string) => String(url).startsWith("/api/projects") ? new Promise<Response>((r) => { answer = r; })
      : Promise.resolve(new Response("{}", { status: 200 }))) as unknown as typeof fetch;
    const app = document.createElement("div");
    const mounted = mountProject(app, "k3f7a2qz", get);
    expect(app.querySelector(".breadcrumb a")?.getAttribute("href")).toBe("/projects");
    const current = app.querySelector('.breadcrumb [aria-current="page"]')!;
    expect(current.classList.contains("crumb-current")).toBe(true);
    expect(current.classList.contains("crumb-dup")).toBe(true);
    expect(app.querySelector('main .skeleton[aria-label="Loading the project…"]')).not.toBeNull();
    answer(new Response(JSON.stringify(view()), { status: 200 }));
    await mounted;
    expect(app.querySelector("main .skeleton")).toBeNull();
    expect(app.querySelector("h1")?.textContent).toBe("SSO for tenants");
  });

  it("says a missing project, and asks nothing for an id that is none", async () => {
    const app = await page(() => new Response("no such project\n", { status: 404 }));
    expect(app.querySelector("h1")?.textContent).toBe("Project");
    expect(app.querySelector(".empty-state h2")?.textContent).toBe("No such project");
    expect(app.querySelector(".empty-state a")?.getAttribute("href")).toBe("/projects");
    const seen: string[] = [];
    const bad = document.createElement("div");
    await mountProject(bad, "NOPE", fake({}, seen));
    expect(bad.querySelector(".empty-state")).not.toBeNull();
    expect(seen.filter((u) => u.startsWith("/api/projects"))).toEqual([]);
  });

  it("says an unavailable project beside Retry, which loads it", async () => {
    let down = true;
    const app = await page(() => (down ? new Response("", { status: 503 }) : json(view())));
    expect(app.querySelector(".fetch-error .notice")?.textContent).toBe("This project is unavailable (503).");
    down = false;
    app.querySelector<HTMLButtonElement>(".fetch-error button")!.click();
    await vi.waitFor(() => expect(app.querySelector(".project-summary")).not.toBeNull());
    expect(app.querySelector(".fetch-error")).toBeNull();
  });

  it("refreshes in place: the title, the rows, and a notice when a refresh fails", async () => {
    const m = manual();
    let answer: () => Response = () => json(view());
    const app = await page(() => answer(), NOW, m.refresh);
    answer = () => json(view({ title: "SSO for every tenant", progress: { done: 2, total: 5 } }));
    m.fires.at(-1)!();
    await vi.waitFor(() => expect(app.querySelector("h1")?.textContent).toBe("SSO for every tenant"));
    expect(app.querySelector(".project-progress")?.textContent).toBe("2 of 5 done");
    expect(app.querySelector('.breadcrumb [aria-current="page"]')?.textContent).toBe("SSO for every tenant");
    answer = () => new Response("", { status: 503 });
    m.fires.at(-1)!();
    await vi.waitFor(() => expect(app.querySelector(".list-tools .notice")?.textContent).toBe("This project is unavailable (503)."));
    expect(app.querySelector(".project-progress")?.textContent).toBe("2 of 5 done"); // the last view stays
  });

  it("changes only the age when a refresh brings nothing new, and keeps the focus when it does", async () => {
    const m = manual();
    let now = NOW;
    let v = view();
    const app = document.createElement("div");
    document.body.append(app);
    await mountProject(app, "k3f7a2qz", fake({ "/api/projects/k3f7a2qz": () => json(v) }), undefined, m.refresh, () => now);
    const synced = app.querySelector(".project-synced")!;
    expect(synced.textContent).toBe("Last synced just now");
    expect(synced.closest("[role=status], [aria-live]")).toBeNull();
    const link = app.querySelector<HTMLElement>('.project-card[data-keep="acme/web#9"] a.task-link')!;
    link.focus();
    now += 120_000;
    v = view({ observedAt: "2026-12-16T10:03:11Z" });
    m.fires.at(-1)!();
    await vi.waitFor(() => expect(synced.textContent).toBe("Last synced 1 min ago"));
    expect(link.isConnected).toBe(true);
    v = view({ steps: [{ number: 1, state: "now", members: [member(400, "First"), ...view().steps[1].members] }] });
    m.fires.at(-1)!();
    await vi.waitFor(() => expect(link.isConnected).toBe(false));
    expect(document.activeElement?.textContent).toBe("Tenant picker");
    app.remove();
  });

  // Shown to everyone who sees the project: the page reads GET /api/projects/{id} and nothing else.
  it("offers New task on an open project, linking to the Rooms page's form with the project named", async () => {
    const root = await page(view());
    const link = root.querySelector('a.project-new-task[data-act="new-task"]') as HTMLAnchorElement;
    expect(link.textContent).toBe("New task");
    expect(link.getAttribute("href")).toBe("/?new=1&into=k3f7a2qz");
    expect(link.hidden).toBe(false);
  });

  it("offers no New task on a closed project", async () => {
    const root = await page(view({ state: "closed", closedAt: "2026-12-15T10:00:00Z" }));
    expect((root.querySelector("a.project-new-task") as HTMLAnchorElement).hidden).toBe(true);
  });

  it("sets an author's login as text", async () => {
    const app = await page(view({ steps: [{ number: 1, state: "now", members: [member(413, "OIDC client", { author: "<img src=x onerror=alert(1)>" }), member(415, "No task yet")] }] }));
    expect([...app.querySelectorAll(".project-card")].map((c) => text(c.querySelector(".chip-author")))).toEqual(["by @<img src=x onerror=alert(1)>", undefined]);
    expect(app.querySelector(".project-steps img")).toBeNull();
  });

  it("toggles Notify me / Notifying you in the project header via PUT and DELETE /api/subscriptions/project/{id}", async () => {
    const calls: { url: string; method: string; body?: string }[] = [];
    let failNext = false;
    const get = ((input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      calls.push({ url, method, body: typeof init?.body === "string" ? init.body : undefined });
      if (url === "/api/install") return Promise.resolve(json({ unsafe: [], capabilities: { projects: true } }));
      if (url === "/api/projects/k3f7a2qz") return Promise.resolve(json(view({ following: false })));
      if (url === "/api/subscriptions/project/k3f7a2qz") {
        if (failNext) return Promise.resolve(new Response("", { status: 503 }));
        return Promise.resolve(method === "DELETE"
          ? new Response(null, { status: 204 })
          : json({ kind: "project", id: "k3f7a2qz", mode: "follow", updatedAt: "2026-12-19T12:00:00Z" }));
      }
      return Promise.resolve(new Response("", { status: 404 }));
    }) as typeof fetch;

    const app = document.createElement("div");
    await mountProject(app, "k3f7a2qz", get);
    const btn = app.querySelector<HTMLButtonElement>('button[data-act="follow-project"]')!;
    expect(btn).not.toBeNull();
    expect([btn.textContent, btn.getAttribute("aria-pressed")]).toEqual(["Notify me", "false"]);

    // Follow -> PUT {"mode":"follow"}.
    btn.click();
    await vi.waitFor(() => expect(btn.getAttribute("aria-pressed")).toBe("true"));
    expect(btn.textContent).toBe("Notifying you");
    expect(calls.at(-1)).toEqual({ url: "/api/subscriptions/project/k3f7a2qz", method: "PUT", body: '{"mode":"follow"}' });

    // Unfollow -> DELETE.
    btn.click();
    await vi.waitFor(() => expect(btn.getAttribute("aria-pressed")).toBe("false"));
    expect(btn.textContent).toBe("Notify me");
    expect(calls.at(-1)).toEqual({ url: "/api/subscriptions/project/k3f7a2qz", method: "DELETE", body: undefined });

    // Failure preserves state and reports via notice.
    failNext = true;
    btn.click();
    await vi.waitFor(() => expect(app.querySelector(".list-tools .notice")?.textContent).toMatch(/503/));
    expect([btn.textContent, btn.getAttribute("aria-pressed")]).toEqual(["Notify me", "false"]);

    // Initial following: true renders Following on first paint.
    const followedApp = await page(view({ following: true }));
    const followedBtn = followedApp.querySelector<HTMLButtonElement>('button[data-act="follow-project"]')!;
    expect([followedBtn.textContent, followedBtn.getAttribute("aria-pressed")]).toEqual(["Notifying you", "true"]);
  });

  it("does not let a stale background refresh overwrite a user Follow toggle", async () => {
    const m = manual();
    let resolveSlowRefresh!: (r: Response) => void;
    let projectReads = 0;
    const get = ((input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/install") return Promise.resolve(json({ unsafe: [], capabilities: { projects: true } }));
      if (url === "/api/projects/k3f7a2qz") {
        projectReads++;
        if (projectReads === 1) return Promise.resolve(json(view({ following: false })));
        return new Promise<Response>((res) => { resolveSlowRefresh = res; });
      }
      if (url === "/api/subscriptions/project/k3f7a2qz" && init?.method === "PUT") {
        return Promise.resolve(json({ kind: "project", id: "k3f7a2qz", mode: "follow", updatedAt: "2026-12-19T12:00:00Z" }));
      }
      return Promise.resolve(new Response("", { status: 404 }));
    }) as typeof fetch;

    const app = document.createElement("div");
    await mountProject(app, "k3f7a2qz", get, undefined, m.refresh, () => NOW);
    const btn = app.querySelector<HTMLButtonElement>('button[data-act="follow-project"]')!;
    expect(btn.getAttribute("aria-pressed")).toBe("false");

    // Start a slow background refresh before the user clicks Follow.
    m.fires.at(-1)!();
    await vi.waitFor(() => expect(projectReads).toBe(2));

    // User toggles Follow while the refresh is still in flight.
    btn.click();
    await vi.waitFor(() => expect(btn.getAttribute("aria-pressed")).toBe("true"));

    // The stale refresh resolves with following=false: must NOT overwrite the user's Following state.
    resolveSlowRefresh(json(view({ title: "Refreshed title", following: false })));
    await vi.waitFor(() => expect(app.querySelector("h1")?.textContent).toBe("Refreshed title"));
    expect([btn.textContent, btn.getAttribute("aria-pressed")]).toEqual(["Notifying you", "true"]);
  });
});
