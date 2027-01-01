// SPDX-License-Identifier: Apache-2.0

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { nav } from "../src/api";
import { draftKey } from "../src/newtask";
import { mountPlan, planRoute, type PlanApproval, type PlanCheck, type PlanIssue } from "../src/plan-page";

const P = "acme/platform", W = "acme/web";
const WORKFLOWS = [
  { name: "standard", description: "One implementer, one reviewer.", microUSD: 5_100_000 },
  { name: "quick", description: "One implementer.", microUSD: 1_020_000 },
];
const issue = (index: number, repository: string, title: string, over: Partial<PlanIssue> = {}): PlanIssue =>
  ({ index, repository, title, workflow: "standard", microUSD: 5_100_000, ...over });
const filedAs = (n: number, repository = P) => ({ issue: n, url: `https://github.com/${repository}/issues/${n}` });
const DOES = "Maku files an umbrella issue and 3 issues in 2 repositories, links them in this order, and starts each one when its turn comes.";

// Three issues of two repositories in three steps; one is for each of the changes a test makes.
function approval(over: Partial<PlanApproval> = {}, issues: Record<number, Partial<PlanIssue>> = {}): PlanApproval {
  return {
    project: { title: "Runs on <b>spot</b> nodes", body: "Light tasks run on <b>spot</b> nodes.", repository: P },
    steps: [
      { number: 1, issues: [issue(1, P, "runs: the pool", issues[1])] },
      { number: 2, issues: [issue(2, P, "page: show the node", { waits: "Waits for “runs: the pool”", ...issues[2] })] },
      { number: 3, releases: [{ repository: P, state: "waiting", title: "You release platform", text: "once 1 of its 2 issues is merged.", waitedBy: 1 }],
        issues: [issue(3, W, "<i>factory</i>: light tasks", { waits: "Waits for a platform release with “runs: the pool”", ...issues[3] })] },
    ],
    repositories: [{ repository: P, canStart: true, workflows: WORKFLOWS }, { repository: W, canStart: true, workflows: WORKFLOWS }],
    issues: 3, microUSD: 15_300_000, does: [DOES], label: "Start 3 issues, up to $15.30", ...over,
  };
}
const check = (a: PlanApproval | undefined = approval(), over: Partial<PlanCheck> = {}): PlanCheck => ({
  id: "h1", hash: "sha256:1", canStart: true, approval: a,
  issues: [1, 2, 3].map((index) => ({ index, body: `## Goal\nIssue ${index} says <b>why</b>.` })), ...over,
});

type Answer = PlanCheck | { status: number; body: unknown } | Error | Promise<PlanCheck>;
const no = (status: number, error: string, message = "") => ({ status, body: { error, message } });
const filed = (body: unknown) => ({ status: 201, body });

// broker answers the plan's two routes, each from its own list, in order, and keeps what was asked.
function broker(checks: Answer[], starts: Answer[] = []) {
  const calls: { url: string; body: Record<string, unknown> }[] = [];
  const get = (async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input);
    if (!url.startsWith("/api/handoffs/")) return new Response("", { status: 404 });
    calls.push({ url, body: JSON.parse(String(init?.body)) as Record<string, unknown> });
    const next = await (url.endsWith("/start") ? starts : checks).shift();
    if (!next) throw new Error(`no answer left for ${url}`);
    if (next instanceof Error) throw next;
    return "status" in next ? new Response(JSON.stringify(next.body), { status: next.status }) : new Response(JSON.stringify(next));
  }) as typeof fetch;
  const asked = (act: string) => calls.filter((c) => c.url.includes(`/${act}`)).map((c) => c.body);
  return { get, calls, asked };
}

async function page(b: ReturnType<typeof broker>): Promise<HTMLElement> {
  const app = document.createElement("div");
  document.body.append(app);
  await mountPlan(app, "h1", b.get);
  return app;
}
const text = (e: Element | null | undefined) => e?.textContent?.replace(/\s+/g, " ").trim() ?? "";
const row = (app: HTMLElement, n: number) => app.querySelector<HTMLElement>(`.plan-issue[data-keep="issue ${n}"]`)!;
const cost = (app: HTMLElement, n: number) => text(row(app, n).querySelector(".plan-cost"));
const workflow = (app: HTMLElement, n: number) => row(app, n).querySelector<HTMLSelectElement>('select[name="workflow"]');
const planFirst = (app: HTMLElement, n: number) => row(app, n).querySelector<HTMLInputElement>('input[name="planFirst"]');
const startButton = (app: HTMLElement) => app.querySelector<HTMLButtonElement>('button[data-act="start-plan"]');
const said = (app: HTMLElement) => text(app.querySelector(".plan-said"));
const does = (app: HTMLElement) => [...app.querySelectorAll(".plan-does > *")].map(text);
const refs = (app: HTMLElement) => [1, 2, 3].map((n) => text(row(app, n).querySelector(".project-ref")));
const pick = (s: HTMLSelectElement | null, value: string) => { s!.value = value; s!.dispatchEvent(new Event("change")); };

let went: string[];
beforeEach(() => {
  went = [];
  vi.spyOn(nav, "replace").mockImplementation((url) => { went.push(url); });
});
afterEach(() => {
  vi.restoreAllMocks();
  vi.useRealTimers();
  sessionStorage.clear();
  document.body.replaceChildren();
});

describe("planRoute", () => {
  it("reads a plan's id out of its path alone", () => {
    expect(["/plans/h1", "/plans/", "/plans", "/plans/h1/x", "/projects/h1"].map(planRoute)).toEqual(["h1", "", "", "", ""]);
  });
});

describe("a plan's page", () => {
  it("is its project's page before it runs", async () => {
    const b = broker([check()]);
    const app = await page(b);
    expect(b.calls).toEqual([{ url: "/api/handoffs/h1/check?projects=1", body: {} }]);
    expect(app.querySelector("h1")?.textContent).toBe("Runs on <b>spot</b> nodes"); // somebody's words, as text
    expect(document.title).toBe("Runs on <b>spot</b> nodes · Maku");
    expect(text(app.querySelector(".breadcrumb"))).toBe("Projects/Plan");
    expect([...app.querySelectorAll(".project-steps > li")].map((li) => text(li.querySelector(".project-step-name") ?? li.querySelector("p"))))
      .toEqual(["Step 1", "Step 2", "You release platform once 1 of its 2 issues is merged.", "Step 3"]);
    expect([...app.querySelectorAll(".plan-issue summary")].map((s) => [...s.children].map(text))).toEqual([
      ["platform", "runs: the pool", "standard · $5.10"],
      ["platform", "page: show the node", "standard · $5.10"],
      ["web", "<i>factory</i>: light tasks", "standard · $5.10"],
    ]);
    expect(app.querySelector(".plan-issue summary")?.getAttribute("aria-label")).toBe("platform runs: the pool, standard\u00a0· $5.10. Open to read the issue and change options.");
    expect(text(app.querySelector(".project-note"))).toBe("Open an issue to read its text, choose its workflow, or set Plan first.");
    expect(app.querySelector("main b, main i")).toBeNull();
    expect(does(app)).toEqual([DOES]);
    expect(startButton(app)?.textContent).toBe("Start 3 issues, up to $15.30");
    expect(startButton(app)?.getAttribute("aria-describedby")).toBe(app.querySelector(".plan-does")!.id);
  });

  it("opens an issue on what it waits for and its text, and the umbrella issue on its own", async () => {
    const app = await page(broker([check()]));
    expect(text(row(app, 1).querySelector(".plan-waits"))).toBe("");
    expect(text(row(app, 3).querySelector(".plan-waits"))).toBe("Waits for a platform release with “runs: the pool”");
    expect(row(app, 3).querySelector("pre")?.textContent).toBe("## Goal\nIssue 3 says <b>why</b>.");
    expect([...app.querySelectorAll("details")].some((d) => d.open)).toBe(false); // one line each, until it is asked for
    const umbrella = app.querySelector(".plan-umbrella")!;
    expect([...umbrella.children].map(text)).toEqual(["The umbrella issue, in acme/platform", "Light tasks run on <b>spot</b> nodes."]);
  });

  it("says which project a plan adds to, and leads there", async () => {
    const line = "Maku files 3 issues in 2 repositories under this project, links them in this order, adds $15.30 to the project's amount, and starts each one when its turn comes.";
    const project = { id: "k3f7a2qz", title: "SSO for tenants", repository: P, issue: 412, url: `https://github.com/${P}/issues/412` };
    const app = await page(broker([check(approval({ project, does: [line] }))]));
    expect(app.querySelector("h1")?.textContent).toBe("Add to SSO for tenants");
    expect([...app.querySelectorAll(".project-summary a")].map((a) => [text(a), a.getAttribute("href")])).toEqual([
      ["Open the project", "/projects/k3f7a2qz"], ["acme/platform#412 ↗", `https://github.com/${P}/issues/412`]]);
    expect(app.querySelector(".plan-umbrella")).toBeNull();
    expect(does(app)).toEqual([line]);
  });

  it("names whoever may start the issues that this Start leaves", async () => {
    const others = "You can't start tasks in web: its issue waits until @sam or @kim starts it from the project's page.";
    const app = await page(broker([check(approval({
      repositories: [{ repository: P, canStart: true, workflows: WORKFLOWS }, { repository: W, canStart: false, canStartWhy: "not_maintainer", starters: ["sam", "kim"] }],
      issues: 2, microUSD: 10_200_000, does: [DOES, others], label: "Start 2 issues, up to $10.20",
    }))]));
    expect([1, 2, 3].map((n) => cost(app, n))).toEqual(["standard · $5.10", "standard · $5.10", "standard · not in this Start"]);
    expect(does(app)).toEqual([DOES, others]);
    expect(workflow(app, 3)).toBeNull(); // a maintainer's choice
    expect(planFirst(app, 3)).toBeNull(); // hidden on repositories the viewer cannot start in
    expect(row(app, 3).querySelector("summary")?.getAttribute("aria-label")).toBe("web <i>factory</i>: light tasks, standard\u00a0· not in this Start. Open to read the issue.");
  });

  it("has no Start when there is nothing to press, and says why", async () => {
    const ask = "You can't start tasks in platform: ask @ann.";
    for (const [name, over, want] of [
      ["someone else's to start", { canStart: false, canStartWhy: "not_maintainer" }, [ask]],
      ["no start from here", { canStart: false, canStartWhy: "repository_not_offered" }, [ask, "Starting tasks from here is not offered on this repository."]],
      ["nothing left to start", { canStart: true }, [ask]],
    ] as const) {
      const a = approval({ label: undefined, issues: 0, microUSD: 0, does: [ask],
        repositories: [P, W].map((repository) => ({ repository, canStart: false, canStartWhy: "not_maintainer", starters: ["ann"] })) });
      const app = await page(broker([check(a, over)]));
      expect(startButton(app), name).toBeNull();
      expect(does(app), name).toEqual(want);
      expect(cost(app, 1), name).toBe("standard · $5.10"); // what it would cost
    }
  });

  it("says when there is no such plan, and when it is not a project's", async () => {
    for (const [name, answer, want] of [
      ["an old plan", no(404, "handoff_expired", "handoff_expired: start a new handoff"), "No such plan"],
      ["one of a single task", check(undefined, { approval: undefined }), "This plan makes no project"],
    ] as const) {
      const app = await page(broker([answer]));
      expect(app.querySelector(".empty-state h2")?.textContent, name).toBe(want);
      expect(app.querySelector(".plan, .plan-start"), name).toBeNull();
    }
  });

  it("asks for the link to GitHub when there is no reading the plan without it", async () => {
    const app = await page(broker([no(403, "not_linked", "your account is not linked to GitHub, so the broker cannot tell what you may write; link it first")]));
    expect([...app.querySelector(".empty-state")!.children].map(text)).toEqual(["Link your GitHub account", "Maku reads there what you may start. Then open this page again.", "Link your GitHub account"]);
    expect(app.querySelector(".empty-state a")?.getAttribute("href")).toBe("/link/github");
  });

  it("says in its own words what the broker tells a coding agent", async () => {
    for (const [error, rest, want] of [
      ["project_paused", "someone paused this project: resume it on its page, then try again", "The project is paused. Resume it first."],
      ["project_read_only", "you can see this project but cannot add to it: you need write access to acme/platform", "you can see this project but cannot add to it: you need write access to acme/platform"],
    ]) {
      const app = await page(broker([no(409, error, `${error}: ${rest}`)]));
      expect(app.querySelector(".fetch-error .notice")?.textContent, error).toBe(want);
    }
  });

  it("shows why a plan is refused, with a way to ask again", async () => {
    const app = await page(broker([no(403, "no_write", "issue 3: you cannot write to acme/web"), new Error("offline"), check()]));
    expect(app.querySelector(".fetch-error .notice")?.textContent).toBe("issue 3: you cannot write to acme/web");
    const retry = () => app.querySelector<HTMLButtonElement>('button[data-act="retry"]')!.click();
    retry();
    await vi.waitFor(() => expect(app.querySelector(".fetch-error .notice")?.textContent).toBe("This plan is unavailable: offline."));
    retry();
    await vi.waitFor(() => expect(row(app, 1)).not.toBeNull());
  });

  it("shows a loading skeleton while the plan is in flight", async () => {
    let answer!: (v: PlanCheck) => void;
    const app = document.createElement("div");
    document.body.append(app);
    const pending = mountPlan(app, "h1", broker([new Promise<PlanCheck>((done) => { answer = done; })]).get);
    expect(app.querySelector('main .skeleton[aria-label="Loading the plan…"]')).not.toBeNull();
    answer(check());
    await pending;
    expect(app.querySelector("main .skeleton")).toBeNull();
  });

  it("handles a plan with no steps without producing an invalid --plan-ref", async () => {
    const app = await page(broker([check(approval({ steps: [] }))]));
    const steps = app.querySelector<HTMLElement>(".project-steps")!;
    expect(steps.style.getPropertyValue("--plan-ref")).toBe("0ch");
  });
});

describe("what may still change before the press", () => {
  const quick = () => check(approval({ issues: 3, microUSD: 11_220_000, label: "Start 3 issues, up to $11.22" }, { 2: { workflow: "quick", microUSD: 1_020_000 } }), { hash: "sha256:2" });

  it("gives an issue another workflow: its amount and the total follow", async () => {
    const b = broker([check(), quick(), check()]);
    const app = await page(b);
    row(app, 2).querySelector("details")!.open = true;
    expect([...workflow(app, 2)!.options].map((o) => o.textContent)).toEqual([
      "standard (default, One implementer, one reviewer, up to $5.10)", "quick (One implementer, up to $1.02)"]);
    workflow(app, 2)!.focus();
    pick(workflow(app, 2), "quick");
    expect(startButton(app)!.disabled).toBe(true); // nobody starts at an amount that is changing
    await vi.waitFor(() => expect(cost(app, 2)).toBe("quick · $1.02"));
    expect(b.asked("check").at(-1)).toEqual({ issue: 2, workflow: "quick" });
    expect([startButton(app)!.textContent, startButton(app)!.disabled]).toEqual(["Start 3 issues, up to $11.22", false]);
    expect(text(app.querySelector(".sr-only[role=status]"))).toBe("Updated: Start 3 issues, up to $11.22"); // for who cannot see it change
    expect(row(app, 2).querySelector("details")!.open).toBe(true);
    expect(document.activeElement).toBe(workflow(app, 2));

    pick(workflow(app, 2), "standard"); // the repository's default has no name of its own on the wire
    await vi.waitFor(() => expect(cost(app, 2)).toBe("standard · $5.10"));
    expect(b.asked("check").at(-1)).toEqual({ issue: 2, workflow: "" });
  });

  it("asks an issue for a plan first, or not", async () => {
    const b = broker([check(), check(approval({}, { 1: { outcome: "plan-first" } })), check()]);
    const app = await page(b);
    planFirst(app, 1)!.click();
    await vi.waitFor(() => expect(cost(app, 1)).toBe("standard · plan first · $5.10"));
    expect(planFirst(app, 1)!.checked).toBe(true);
    planFirst(app, 1)!.click();
    await vi.waitFor(() => expect(cost(app, 1)).toBe("standard · $5.10"));
    expect(b.asked("check").slice(1)).toEqual([{ issue: 1, outcome: "plan-first" }, { issue: 1, outcome: "change" }]);
  });

  it("hides Plan first when the repository does not allow plan-first outcome", async () => {
    const app = await page(broker([check(approval({
      repositories: [
        { repository: P, canStart: true, workflows: WORKFLOWS, outcomes: ["change"] },
        { repository: W, canStart: true, workflows: WORKFLOWS, outcomes: ["change", "plan-first"] },
      ],
    }))]));
    expect(planFirst(app, 1)).toBeNull();
    expect(workflow(app, 1)).not.toBeNull();
    expect(planFirst(app, 3)).not.toBeNull();
  });

  it("sends one change at a time, and draws the plan once all are in", async () => {
    let first!: (c: PlanCheck) => void;
    const both = check(approval({ label: "Start 3 issues, up to $7.14" }, { 1: { workflow: "quick", microUSD: 1_020_000 }, 2: { workflow: "quick", microUSD: 1_020_000 } }));
    const b = broker([check(), new Promise<PlanCheck>((done) => { first = done; }), both]);
    const app = await page(b);
    pick(workflow(app, 2), "quick");
    pick(workflow(app, 1), "quick");
    await Promise.resolve();
    expect(b.asked("check")).toHaveLength(2); // the page's own, and the first change
    first(quick());
    await vi.waitFor(() => expect(startButton(app)!.textContent).toBe("Start 3 issues, up to $7.14"));
    expect(b.asked("check").slice(1)).toEqual([{ issue: 2, workflow: "quick" }, { issue: 1, workflow: "quick" }]);
    expect(startButton(app)!.disabled).toBe(false);
  });

  it("keeps the plan it has when a change is refused or lost, and says so", async () => {
    const b = broker([check(), no(503, "catalogue_unavailable", "The factory did not answer."), new Error("offline")]);
    const app = await page(b);
    pick(workflow(app, 2), "quick");
    await vi.waitFor(() => expect(said(app)).toBe("The factory did not answer."));
    expect(text(app.querySelector(".sr-only[role=status]"))).toBe("");
    expect([workflow(app, 2)!.value, cost(app, 2), startButton(app)!.disabled]).toEqual(["standard", "standard · $5.10", false]);
    expect(does(app)).toEqual([DOES]);
    planFirst(app, 2)!.click();
    await vi.waitFor(() => expect(said(app)).toBe("The plan is not changed: offline. Try again."));
    expect(planFirst(app, 2)!.checked).toBe(false);
  });

  it("rereads the plan when a change is refused with plan_filed", async () => {
    const alreadyFiled = check(
      approval({ project: { ...approval().project, ...filedAs(1230) } }, { 1: { filed: filedAs(1231) } }),
      { filed: [{ index: 1, toStart: true }] },
    );
    const b = broker([check(), no(409, "plan_filed", "Some issues are already filed."), alreadyFiled]);
    const app = await page(b);
    pick(workflow(app, 2), "quick");
    await vi.waitFor(() => expect(said(app)).toBe("Some issues are already filed."));
    expect(b.asked("check")).toEqual([{}, { issue: 2, workflow: "quick" }, {}]);
    expect(refs(app)).toEqual(["platform#1231", "platform", "web"]);
    expect(app.querySelector("select, input")).toBeNull();
    expect(app.querySelector(".project-note")).toBeNull();
    expect(row(app, 1).querySelector("summary")?.getAttribute("aria-label")).toBe("platform#1231 runs: the pool, standard\u00a0· $5.10. Open to read the issue.");
  });
});

describe("one press", () => {
  const more = (n: number, issues: unknown[]) => filed({ more: true, text: `${n} of 4 filed`, project: { id: "", ...filedAs(1230) }, issues });
  const one = { index: 1, ...filedAs(1231) }, two = { index: 2, ...filedAs(1232) }, three = { index: 3, ...filedAs(77, W) };
  const all = filed({ project: { id: "n3w2pr7j", ...filedAs(1230) }, issues: [one, two, three] });
  const cut = (...issues: { index: number; issue: number; url: string }[]) => check(
    approval({ project: { ...approval().project, ...filedAs(1230) }, does: [`${issues.length + 1} of 4 are filed already. Start files the rest, links them in this order, and starts each one when its turn comes.`] },
      Object.fromEntries(issues.map((i) => [i.index, { filed: { issue: i.issue, url: i.url } }]))),
    { filed: issues.map((i) => ({ ...i, toStart: true })) });
  const press = (app: HTMLElement) => startButton(app)!.click();

  it("files the plan in as many requests as it takes, and ends on the project's page", async () => {
    let last!: (c: PlanCheck) => void;
    const b = broker([check()], [more(1, []), more(3, [one, two]), new Promise<PlanCheck>((done) => { last = done; })]);
    const app = await page(b);
    sessionStorage.setItem(draftKey, JSON.stringify({ text: "runs on spot nodes", plan: "h1" }));
    press(app);
    expect([startButton(app)!.textContent, startButton(app)!.disabled]).toEqual(["Starting…", true]);
    expect(workflow(app, 1)).toBeNull(); // what is being filed does not change any more
    await vi.waitFor(() => expect(said(app)).toBe("3 of 4 filed"));
    expect(does(app)).toEqual([]);
    expect(refs(app)).toEqual(["platform#1231", "platform#1232", "web"]);
    expect(went).toEqual([]);
    last(all.body as PlanCheck);
    await vi.waitFor(() => expect(went).toEqual(["/projects/n3w2pr7j"]));
    expect(b.asked("start")).toEqual([{ hash: "sha256:1" }, { hash: "sha256:1" }, { hash: "sha256:1" }]);
    expect(sessionStorage.getItem(draftKey)).toBeNull(); // New task does not offer it a second time
    expect(startButton(app)!.disabled).toBe(true);
  });

  it("ends on the list of projects when the answer names none", async () => {
    const app = await page(broker([check()], [filed({ project: { id: "" }, issues: [] })]));
    press(app);
    await vi.waitFor(() => expect(went).toEqual(["/projects"]));
  });

  it("says what is filed when GitHub stops it, numbers those rows, and the next press files the rest", async () => {
    const message = "2 of 3 issues are filed: #1231 and web#77. GitHub did not take the next one. Start again to file the rest.";
    const b = broker([check(), cut(one, three)], [no(503, "start_failed", message), all]);
    const app = await page(b);
    expect(refs(app)).toEqual(["platform", "platform", "web"]);
    startButton(app)!.focus();
    press(app);
    await vi.waitFor(() => expect(said(app)).toBe(message));
    expect(refs(app)).toEqual(["platform#1231", "platform", "web#77"]); // the issues of the sentence, in either repository
    expect(app.querySelector<HTMLElement>(".plan-said")!.dataset.tone).toBe("bad");
    expect(does(app)).toEqual([]); // the sentence above says it
    expect([startButton(app)!.textContent, startButton(app)!.disabled]).toEqual(["Start 3 issues, up to $15.30", false]);
    expect(document.activeElement).toBe(startButton(app));
    press(app);
    expect(said(app)).toBe("");
    await vi.waitFor(() => expect(went).toEqual(["/projects/n3w2pr7j"]));
  });

  it("waits for another press of the same plan, then goes on by itself", async () => {
    vi.useFakeTimers();
    const message = "This plan is already being started. Open it again in a moment.";
    const b = broker([check()], [no(409, "start_running", message), all]);
    const app = await page(b);
    press(app);
    await vi.advanceTimersByTimeAsync(2_900);
    expect([said(app), b.asked("start").length, startButton(app)!.disabled]).toEqual(["This plan is already being started, maybe in another tab.", 1, true]);
    await vi.advanceTimersByTimeAsync(200);
    expect(went).toEqual(["/projects/n3w2pr7j"]);
  });

  it("gives the button back when the other press never ends", async () => {
    vi.useFakeTimers();
    const message = "This plan is already being started. Open it again in a moment.";
    const app = await page(broker([check(), check()], Array.from({ length: 30 }, () => no(409, "start_running", message))));
    press(app);
    await vi.advanceTimersByTimeAsync(60_000);
    expect([said(app), startButton(app)!.disabled]).toEqual([message, false]);
  });

  it("starts nothing when the plan changed since it was read, and shows the new one", async () => {
    const dearer = check(approval({ label: "Start 3 issues, up to $18.00", microUSD: 18_000_000 }), { hash: "sha256:9" });
    const b = broker([check(), dearer], [no(409, "plan_changed", "the plan was superseded; the newer one is the one to confirm"), all]);
    const app = await page(b);
    press(app);
    await vi.waitFor(() => expect(said(app)).toBe("The plan changed since you read it. Read it again, then start it."));
    expect(startButton(app)!.textContent).toBe("Start 3 issues, up to $18.00");
    expect(does(app)).toEqual([DOES]);
    expect([b.asked("start").length, went]).toEqual([1, []]);
    press(app);
    await vi.waitFor(() => expect(went).toHaveLength(1));
    expect(b.asked("start").at(-1)).toEqual({ hash: "sha256:9" });
  });

  it("says why nothing is started, and not that Start would do it", async () => {
    const message = "Every issue is filed and linked, and nothing is started: web#77 was changed on GitHub after it was filed, so it is not what you approved. Read it there, then start the project from its page.";
    const b = broker([check(), cut(one, two, three)], [no(409, "edited_issue", message)]);
    const app = await page(b);
    press(app);
    await vi.waitFor(() => expect(said(app)).toBe(message));
    expect([does(app), refs(app)]).toEqual([[], ["platform#1231", "platform#1232", "web#77"]]);
  });

  it("has no plan to show any more once it is gone, or the account is unlinked", async () => {
    for (const [refused, want] of [[no(404, "handoff_expired", "handoff_expired: start a new handoff"), "No such plan"],
      [no(403, "not_linked", "Link your GitHub account before starting a task."), "Link your GitHub account"]] as const) {
      const app = await page(broker([check()], [refused]));
      startButton(app)!.click();
      await vi.waitFor(() => expect(app.querySelector(".empty-state h2")?.textContent).toBe(want));
      expect(app.querySelector(".plan, .plan-start"), want).toBeNull();
    }
  });

  it("does not overwrite document.title or h1 in paint after 404 handoff_expired or 403 not_linked", async () => {
    for (const [refused, want] of [[no(404, "handoff_expired", "handoff_expired: start a new handoff"), "No such plan"],
      [no(403, "not_linked", "Link your GitHub account before starting a task."), "Link your GitHub account"]] as const) {
      let answer!: (v: PlanCheck) => void;
      const app = await page(broker([check()], [new Promise<PlanCheck>((done) => { answer = done; })]));
      startButton(app)!.click();
      // Mutate document.title and h1 while start is in flight: if .then(paint) ran after instead(),
      // it would overwrite both back to the plan's title.
      document.title = "after-gone · Maku";
      app.querySelector("h1")!.textContent = "after-gone";
      answer(refused as unknown as PlanCheck);
      await vi.waitFor(() => expect(app.querySelector(".empty-state h2")?.textContent).toBe(want));
      await Promise.resolve();
      expect(document.title, want).toBe("after-gone · Maku");
      expect(app.querySelector("h1")?.textContent, want).toBe("after-gone");
    }
  });

  it("says that a lost connection loses nothing", async () => {
    const app = await page(broker([check(), new Error("offline")], [new Error("offline")]));
    press(app);
    await vi.waitFor(() => expect(said(app)).toBe("Start did not finish: offline. Start again: nothing is filed twice."));
    expect(startButton(app)!.disabled).toBe(false);
  });

  it("opens again where it stopped", async () => {
    const app = await page(broker([cut(one)]));
    expect(text(row(app, 1).querySelector(".project-ref"))).toBe("platform#1231");
    expect([...row(app, 1).querySelectorAll("a")].map((a) => [text(a), a.getAttribute("href")])).toEqual([["Open platform#1231 on GitHub ↗", one.url]]);
    expect(app.querySelector("select, input")).toBeNull();
    expect(app.querySelector(".project-note")).toBeNull();
    expect(row(app, 1).querySelector("summary")?.getAttribute("aria-label")).toBe("platform#1231 runs: the pool, standard\u00a0· $5.10. Open to read the issue.");
    expect(text(app.querySelector(".plan-umbrella a"))).toBe("Open platform#1230 on GitHub ↗");
    expect(does(app)).toEqual(["2 of 4 are filed already. Start files the rest, links them in this order, and starts each one when its turn comes."]);
    expect(startButton(app)).not.toBeNull();
  });

  it("leaves one that somebody filed by hand out of this Start", async () => {
    const byHand = cut(one);
    byHand.filed = [{ ...one, toStart: false }];
    const app = await page(broker([byHand]));
    expect([1, 2].map((n) => cost(app, n))).toEqual(["standard · not in this Start", "standard · $5.10"]);
  });

  it("goes to the project's page when the plan is started already", async () => {
    const started = check(approval({ started: true, label: undefined, project: { id: "n3w2pr7j", title: "Spot", repository: P } }));
    const app = await page(broker([started]));
    expect(went).toEqual(["/projects/n3w2pr7j"]);
    expect(app.querySelector(".plan")).toBeNull(); // nothing flashes on the way
  });

  it("does not overwrite document.title or navigate if unmounted while a request is in flight", async () => {
    // 1. Unmounted during initial check (normal plan -> must not overwrite document.title).
    let answerNormal!: (v: PlanCheck) => void;
    const app0 = document.createElement("div");
    document.body.append(app0);
    const pending0 = mountPlan(app0, "h1", broker([new Promise<PlanCheck>((done) => { answerNormal = done; })]).get);
    app0.replaceChildren(); // another page took its place
    document.title = "Rooms · Maku";
    answerNormal(check());
    await pending0;
    expect(document.title).toBe("Rooms · Maku");
    expect(went).toEqual([]);

    // 2. Unmounted during initial check (started plan -> must not call nav.replace).
    let answerCheck!: (v: PlanCheck) => void;
    const app1 = document.createElement("div");
    document.body.append(app1);
    const pending1 = mountPlan(app1, "h1", broker([new Promise<PlanCheck>((done) => { answerCheck = done; })]).get);
    app1.replaceChildren();
    document.title = "Other page · Maku";
    answerCheck(check(approval({ started: true, project: { id: "n3w2pr7j", title: "Spot", repository: P } })));
    await pending1;
    expect(document.title).toBe("Other page · Maku");
    expect(went).toEqual([]);

    // 3. Unmounted while start is in flight.
    let answerStart!: (v: PlanCheck) => void;
    const app2 = await page(broker([check()], [new Promise<PlanCheck>((done) => { answerStart = done; })]));
    startButton(app2)!.click();
    app2.remove();
    document.title = "Another page · Maku";
    answerStart(all as unknown as PlanCheck);
    await new Promise((done) => setTimeout(done, 0));
    expect(document.title).toBe("Another page · Maku");
    expect(went).toEqual([]);

    // 4. Unmounted during the 3s start_running sleep: no retry and no navigation.
    vi.useFakeTimers();
    const b3 = broker([check()], [no(409, "start_running", "running"), all]);
    const app3 = await page(b3);
    startButton(app3)!.click();
    await vi.advanceTimersByTimeAsync(1_000);
    expect(b3.asked("start").length).toBe(1);
    app3.replaceChildren();
    document.title = "Left during wait · Maku";
    await vi.advanceTimersByTimeAsync(5_000);
    expect(b3.asked("start").length).toBe(1);
    expect(document.title).toBe("Left during wait · Maku");
    expect(went).toEqual([]);
  });
});
