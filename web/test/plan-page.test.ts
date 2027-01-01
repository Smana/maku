// SPDX-License-Identifier: Apache-2.0

import { afterEach, describe, expect, it, vi } from "vitest";
import { mountPlan, planRoute, type PlanApproval, type PlanCheck, type PlanIssue } from "../src/plan-page";

const P = "acme/platform", W = "acme/web";
const WORKFLOWS = [
  { name: "standard", description: "One implementer, one reviewer.", microUSD: 5_100_000 },
  { name: "quick", description: "One implementer.", microUSD: 1_020_000 },
];
const issue = (index: number, repository: string, title: string, over: Partial<PlanIssue> = {}): PlanIssue =>
  ({ index, repository, title, workflow: "standard", microUSD: 5_100_000, ...over });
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

type Answer = PlanCheck | { status: number; body: unknown } | Error;
const no = (status: number, error: string, message = "") => ({ status, body: { error, message } });

// broker answers the plan's check from a list, in order, and keeps what was asked.
function broker(checks: Answer[]) {
  const calls: { url: string; body: Record<string, unknown> }[] = [];
  const get = (async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input);
    if (!url.startsWith("/api/handoffs/")) return new Response("", { status: 404 });
    calls.push({ url, body: JSON.parse(String(init?.body)) as Record<string, unknown> });
    const next = checks.shift();
    if (!next) throw new Error(`no answer left for ${url}`);
    if (next instanceof Error) throw next;
    return "status" in next ? new Response(JSON.stringify(next.body), { status: next.status }) : new Response(JSON.stringify(next));
  }) as typeof fetch;
  return { get, calls };
}

async function page(b: ReturnType<typeof broker>): Promise<HTMLElement> {
  const app = document.createElement("div");
  document.body.append(app);
  await mountPlan(app, "h1", b.get);
  return app;
}
const text = (e: Element | null | undefined) => e?.textContent?.replace(/\s+/g, " ").trim() ?? "";
const row = (app: HTMLElement, n: number) => app.querySelector<HTMLElement>(`.plan-issue[data-keep="issue ${n}"]`)!;

afterEach(() => document.body.replaceChildren());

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
    expect(app.querySelector("main b, main i")).toBeNull();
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
    const project = { id: "k3f7a2qz", title: "SSO for tenants", repository: P, issue: 412, url: `https://github.com/${P}/issues/412` };
    const app = await page(broker([check(approval({ project }))]));
    expect(app.querySelector("h1")?.textContent).toBe("Add to SSO for tenants");
    expect([...app.querySelectorAll(".project-summary a")].map((a) => [text(a), a.getAttribute("href")])).toEqual([
      ["Open the project", "/projects/k3f7a2qz"], ["acme/platform#412 ↗", `https://github.com/${P}/issues/412`]]);
    expect(app.querySelector(".plan-umbrella")).toBeNull();
  });

  it("says when there is no such plan, and when it is not a project's", async () => {
    for (const [name, answer, want] of [
      ["an old plan", no(404, "handoff_expired", "handoff_expired: start a new handoff"), "No such plan"],
      ["one of a single task", check(undefined, { approval: undefined }), "This plan makes no project"],
    ] as const) {
      const app = await page(broker([answer]));
      expect(app.querySelector(".empty-state h2")?.textContent, name).toBe(want);
      expect(app.querySelector(".plan"), name).toBeNull();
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

  it("handles a plan with no steps without producing an invalid --plan-ref", async () => {
    const app = await page(broker([check(approval({ steps: [] }))]));
    const steps = app.querySelector<HTMLElement>(".project-steps")!;
    expect(steps.style.getPropertyValue("--plan-ref")).toBe("0ch");
  });
});
