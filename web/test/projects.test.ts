// SPDX-License-Identifier: Apache-2.0

import { afterEach, describe, expect, it, vi } from "vitest";
import { mountProject, mountProjects, progressWords, projectRoute, staleWords, type ProjectRow, type ProjectView } from "../src/projects";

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

const view = (over: Partial<ProjectView> = {}): ProjectView => ({
  schema: "project/v1", id: "k3f7a2qz", title: "SSO for tenants", url: "https://github.com/acme/platform/issues/412",
  repository: "acme/platform", issue: 412, state: "open", observedAt: "2026-12-16T10:02:11Z",
  progress: { done: 1, total: 3 }, needsYou: 1, costMicroUSD: 8420000, restricted: 0, unserved: 0, truncated: 0,
  groups: [
    { repository: "acme/platform", members: [
      { issue: 413, title: "OIDC client", url: "https://github.com/acme/platform/issues/413", state: "open", room: "h2k9x4mb",
        status: { kind: "running", icon: "●", text: "Implementing" }, needsYou: true, costMicroUSD: 2310000,
        pullRequests: [
          { repository: "acme/platform", number: 420, state: "open", url: "https://github.com/acme/platform/pull/420" },
          { repository: "acme/web", number: 77, state: "merged", url: "https://github.com/acme/web/pull/77" },
        ] },
      { issue: 414, title: "<b>Docs</b>", url: "https://github.com/acme/platform/issues/414", state: "closed", needsYou: false, costMicroUSD: 0 },
    ] },
    { repository: "acme/web", members: [
      { issue: 9, title: "Tenant picker", url: "https://github.com/acme/web/issues/9", state: "open", needsYou: false, costMicroUSD: 0, project: "n5h7c4sb" },
    ] },
  ],
  ...over,
});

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
    const rows = [row(), row({ id: "m4g7b3ra", title: "<img src=x onerror=alert(1)>", issue: 300, needsYou: 0 })];
    await mountProjects(app, fake({ "/api/projects": () => json(rows) }, seen));
    expect(app.querySelector("h1")?.textContent).toBe("Projects");
    expect(app.querySelector('nav.primary-nav a[aria-current="page"]')?.textContent).toBe("Projects");
    expect(document.title).toBe("Projects · Maku");
    const table = app.querySelector("table.project-index")!;
    expect(table.getAttribute("aria-label")).toBe("Projects");
    expect([...table.querySelectorAll("thead th")].map((th) => th.textContent)).toEqual(["Project", "Repositories", "Progress", "Needs you", "Open"]);
    const trs = [...table.querySelectorAll("tbody tr")];
    expect(trs).toHaveLength(2);
    const link = trs[0].querySelector<HTMLAnchorElement>("a.task-link")!;
    expect([link.getAttribute("href"), link.textContent]).toEqual(["/projects/k3f7a2qz", "SSO for tenants"]);
    expect(trs[0].querySelector(".project-issue")?.textContent).toBe("acme/platform#412");
    expect([...trs[0].querySelectorAll("td")].slice(1).map((td) => td.textContent)).toEqual(["2", "4 of 6", "1", "2"]);
    expect(trs[0].querySelector(".needs-pill")?.textContent).toBe("1");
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

  it("says a failed fetch in words, never a blank page", async () => {
    history.replaceState(null, "", "/projects");
    const app = document.createElement("div");
    await mountProjects(app, (() => Promise.reject(new TypeError("Failed to fetch"))) as typeof fetch);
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
    expect(crumb.querySelector('[aria-current="page"]')?.textContent).toBe("SSO for tenants");
    expect(document.title).toBe("SSO for tenants · Maku");
  });

  it("heads the page with progress, what needs you, the cost and the umbrella issue", async () => {
    const app = await page(view());
    const line = app.querySelector(".project-summary")!;
    expect(line.querySelector(".project-progress")?.textContent).toBe("1 of 3 done");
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

  it("groups the members by repository, one table each", async () => {
    const app = await page(view());
    expect([...app.querySelectorAll(".project-group h2")].map((h) => h.textContent)).toEqual(["acme/platform", "acme/web"]);
    const tables = [...app.querySelectorAll("table.project-members")];
    expect(tables.map((t) => t.getAttribute("aria-label"))).toEqual(["Members in acme/platform", "Members in acme/web"]);
    expect([...tables[0].querySelectorAll("thead th")].map((th) => th.textContent)).toEqual(["Issue", "Status", "Pull requests", "Cost"]);
    expect(tables[0].querySelectorAll("tbody tr")).toHaveLength(2);
  });

  it("links a member with a task to its room, with the room's status, pull requests and cost", async () => {
    const app = await page(view());
    const tr = app.querySelector("table.project-members tbody tr")!;
    expect(tr.className).toBe("room-row");
    const link = tr.querySelector<HTMLAnchorElement>("a.task-link")!;
    expect([link.getAttribute("href"), link.textContent]).toEqual(["/r/h2k9x4mb", "#413 OIDC client"]);
    expect(tr.querySelector(".needs-pill")?.textContent).toBe("Needs you");
    expect(tr.querySelector(".row-status")?.getAttribute("data-kind")).toBe("running");
    expect(tr.querySelector(".row-status-words")?.textContent).toBe("Implementing");
    const prs = [...tr.querySelectorAll(".pr-link")];
    expect(prs.map((p) => [p.querySelector("a")?.textContent, p.querySelector("a")?.getAttribute("href"), p.querySelector(".pr-state")?.textContent])).toEqual([
      ["#420 ↗", "https://github.com/acme/platform/pull/420", "open"],
      ["acme/web#77 ↗", "https://github.com/acme/web/pull/77", "merged"],
    ]);
    // A pull request link is not the row's stretched link: it stays clickable above it.
    expect(prs[0].querySelector("a")?.classList.contains("task-link")).toBe(false);
    expect(tr.lastElementChild?.textContent).toBe("$2.31");
  });

  it("links a member without a task to GitHub, with the issue's state", async () => {
    const app = await page(view());
    const tr = app.querySelectorAll("table.project-members tbody tr")[1];
    expect(tr.className).toBe("");
    const link = tr.querySelector<HTMLAnchorElement>("a")!;
    expect([link.getAttribute("href"), link.textContent, link.target]).toEqual(["https://github.com/acme/platform/issues/414", "#414 <b>Docs</b> ↗", "_blank"]);
    expect(app.querySelector("b")).toBeNull();
    expect(tr.querySelector(".chip-phase")?.textContent).toBe("Closed");
    expect(tr.lastElementChild?.textContent).toBe("—");
  });

  it("links a member that is itself a project to that project", async () => {
    const app = await page(view());
    const tr = app.querySelectorAll("table.project-members")[1].querySelector("tbody tr")!;
    expect(tr.querySelector("a.task-link")?.getAttribute("href")).toBe("/projects/n5h7c4sb");
    expect(tr.querySelector(".chip-phase")?.textContent).toBe("Open");
  });

  it("counts below the groups what the viewer cannot see, in singular and plural", async () => {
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
    const empty = await page(view({ groups: [], progress: { done: 0, total: 0 }, needsYou: 0 }));
    expect(empty.querySelector(".project-empty")?.textContent).toMatch(/^No members you can see yet/);
    expect(empty.querySelector("table")).toBeNull();
  });

  it("draws the page's shell before the project is read", async () => {
    let answer = (_: Response) => {};
    const get = ((url: string) => String(url).startsWith("/api/projects") ? new Promise<Response>((r) => { answer = r; })
      : Promise.resolve(new Response("{}", { status: 200 }))) as unknown as typeof fetch;
    const app = document.createElement("div");
    const mounted = mountProject(app, "k3f7a2qz", get);
    expect(app.querySelector(".breadcrumb a")?.getAttribute("href")).toBe("/projects");
    expect(app.querySelector('main .skeleton[aria-label="Loading the project"]')).not.toBeNull();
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
    answer = () => json(view({ title: "SSO for every tenant", progress: { done: 2, total: 3 } }));
    m.fires.at(-1)!();
    await vi.waitFor(() => expect(app.querySelector("h1")?.textContent).toBe("SSO for every tenant"));
    expect(app.querySelector(".project-progress")?.textContent).toBe("2 of 3 done");
    expect(app.querySelector('.breadcrumb [aria-current="page"]')?.textContent).toBe("SSO for every tenant");
    answer = () => new Response("", { status: 503 });
    m.fires.at(-1)!();
    await vi.waitFor(() => expect(app.querySelector(".list-tools .notice")?.textContent).toBe("This project is unavailable (503)."));
    expect(app.querySelector(".project-progress")?.textContent).toBe("2 of 3 done"); // the last view stays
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
    const link = app.querySelector<HTMLElement>("table.project-members a")!;
    link.focus();
    now += 120_000;
    v = view({ observedAt: "2026-12-16T10:03:11Z" });
    m.fires.at(-1)!();
    await vi.waitFor(() => expect(synced.textContent).toBe("Last synced 1 min ago"));
    expect(link.isConnected).toBe(true);
    const [first, ...rest] = v.groups[0].members;
    v = view({ groups: [{ repository: "acme/platform", members: [{ ...rest[0], issue: 400 }, first, ...rest] }] });
    m.fires.at(-1)!();
    await vi.waitFor(() => expect(link.isConnected).toBe(false));
    expect(document.activeElement?.textContent).toBe("#413 OIDC client");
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

  it("renders a by @login author chip on project member rows via textContent", async () => {
    const v = view({
      groups: [
        { repository: "acme/platform", members: [
          { issue: 413, title: "OIDC client", url: "https://github.com/acme/platform/issues/413", state: "open", room: "h2k9x4mb",
            author: "alice", status: { kind: "running", icon: "●", text: "Implementing" }, needsYou: false, costMicroUSD: 0 },
          { issue: 414, title: "Untrusted", url: "https://github.com/acme/platform/issues/414", state: "open", room: "j3k9x4mc",
            author: "<img src=x onerror=alert(1)>", needsYou: false, costMicroUSD: 0 },
          { issue: 415, title: "No task yet", url: "https://github.com/acme/platform/issues/415", state: "open", needsYou: false, costMicroUSD: 0 },
        ] },
      ],
    });
    const app = await page(v);
    const trs = [...app.querySelectorAll("table.project-members tbody tr")];
    expect(trs[0].querySelector(".chip-author")?.textContent).toBe("by @alice");
    expect(trs[1].querySelector(".chip-author")?.textContent).toBe("by @<img src=x onerror=alert(1)>");
    expect(app.querySelector("table.project-members img")).toBeNull();
    expect(trs[2].querySelector(".chip-author")).toBeNull();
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
