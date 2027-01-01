// SPDX-License-Identifier: Apache-2.0

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { absoluteTime } from "../src/format";
import { mountProject, type ProjectMember, type ProjectView } from "../src/projects";

const ID = "k3f7a2qz";
const AT = "2026-12-31T13:05:00Z";
const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });

const member = (issue: number, over: Partial<ProjectMember> = {}): ProjectMember => {
  const repository = over.repository ?? "acme/platform";
  return { repository, issue, title: `Part ${issue}`, url: `https://github.com/${repository}/issues/${issue}`, state: "open", needsYou: false, costMicroUSD: 0,
    status: { kind: "not-started", icon: "○", text: "Not started" }, reason: "not_started", ...over };
};
const waits = (issue: number, reason: string, text: string) =>
  member(issue, { reason, status: { kind: "waiting", icon: "⏳", text } });
const asks = (issue: number) => member(issue, { room: "c3k9x4md", needsYou: true, reason: "needs_you",
  status: { kind: "waiting-pr", icon: "⏳", text: "Waiting — review and approve PR #421" },
  need: { room: "c3k9x4md", kind: "merge", id: "421", label: "Review", text: "Approve pull request #421" } });

// fresh is a project that nobody has started: the viewer may start two of its three issues.
const fresh = (over: Partial<ProjectView> = {}): ProjectView => ({
  schema: "project/v1", id: ID, title: "SSO for tenants", url: "https://github.com/acme/platform/issues/412", repository: "acme/platform", issue: 412,
  state: "open", observedAt: AT, progress: { done: 0, total: 3 }, needsYou: 0, costMicroUSD: 0, restricted: 0, unserved: 0, truncated: 0, mayControl: true,
  start: { issues: [{ repository: "acme/platform", issue: 413 }, { repository: "acme/web", issue: 9 }], amountMicroUSD: 10_200_000, others: [{ repository: "acme/infra", issues: 1 }] },
  steps: [{ number: 1, state: "now", members: [member(413), member(9, { repository: "acme/web" }), member(7, { repository: "acme/infra" })] }], ...over,
});
// going is the same project once it runs: one issue waits for its turn, one was added since.
const going = (over: Partial<ProjectView> = {}): ProjectView => fresh({
  amount: { approvedMicroUSD: 35_700_000, spentMicroUSD: 9_550_000, leftMicroUSD: 20_000_000 }, pending: 1,
  steps: [{ number: 1, state: "now", members: [member(413, { reason: "running", status: { kind: "running", icon: "●", text: "Running — implementer, 12 min" } })] },
    { number: 2, state: "later", members: [waits(9, "blocked", "Waits for #413")] }],
  start: { issues: [{ repository: "acme/platform", issue: 420 }], amountMicroUSD: 5_100_000 }, notStarted: [member(420)], ...over,
});
const short = (over: Partial<ProjectView> = {}): ProjectView => going({ needsYou: 1, start: undefined, notStarted: undefined, pending: 3,
  amount: { approvedMicroUSD: 35_700_000, spentMicroUSD: 34_500_000, leftMicroUSD: 1_200_000, moreMicroUSD: 15_300_000 },
  steps: [{ number: 1, state: "now", members: [waits(413, "amount", "$1.20 of $35.70 left")] }], ...over });

// broker answers each read with the next of views, the last one for good, and each press with the next of presses.
function broker(views: ProjectView[], presses: (() => Response | Promise<Response>)[] = []) {
  const sent: { path: string; body: unknown }[] = [];
  const reads = [...views];
  const get = ((input: RequestInfo | URL, init?: RequestInit) => {
    const path = String(input);
    if (path === "/api/install") return Promise.resolve(json({ unsafe: [] }));
    if (init?.method === "POST") {
      sent.push({ path, body: JSON.parse(String(init.body)) as unknown });
      return Promise.resolve(presses.shift()?.() ?? json({}));
    }
    return Promise.resolve(path === `/api/projects/${ID}` ? json(reads.length > 1 ? reads.shift() : reads[0]) : new Response("", { status: 404 }));
  }) as typeof fetch;
  return { get, sent };
}
function manual() {
  const fires: (() => void)[] = [];
  return { fires, refresh: { clock: { now: () => 0, set: (f: () => void) => fires.push(f), clear: () => {} }, store: localStorage } };
}

let app: HTMLElement;
beforeEach(() => { app = document.createElement("div"); document.body.append(app); });
afterEach(() => { document.body.replaceChildren(); history.replaceState(null, "", "/"); });

async function page(view: ProjectView | ReturnType<typeof broker>, refresh = {}): Promise<HTMLElement> {
  await mountProject(app, ID, "get" in view ? view.get : broker([view]).get, undefined, refresh, () => Date.parse(AT) + 60_000);
  return app;
}
const text = (e: Element | null | undefined) => e?.textContent?.replace(/\s+/g, " ").trim();
const act = (name: string) => app.querySelector<HTMLButtonElement>(`.project button[data-act="${name}"]`);
const acts = () => [...app.querySelectorAll<HTMLElement>(".project button[data-act]")].map((b) => b.dataset.act);
const note = () => text(app.querySelector(".project-note"));
const said = () => [...app.querySelectorAll(".project-said")].map(text);

describe("a project before its Start", () => {
  it("offers one Start with its amount, says how it goes and who starts the rest", async () => {
    await page(fresh());
    expect(acts()).toEqual(["start"]);
    expect([act("start")?.textContent, act("start")?.className]).toEqual(["Start 2 issues, up to $10.20", "primary"]);
    expect(act("start")?.closest(".project-summary")).not.toBeNull();
    expect(note()).toBe("Each issue starts once the ones it waits for are done. You can pause the project at any time. "
      + "1 more waits for someone who may start tasks in acme/infra.");
    expect(app.querySelector(".project-amount")).toBeNull();
    expect(text(app.querySelector(".project-cost"))).toBe("Cost $0.00");
  });

  it("gives no button to someone who may start none of it, and says who may", async () => {
    await page(fresh({ mayControl: undefined, start: { issues: [], amountMicroUSD: 0, others: [{ repository: "acme/platform", issues: 1 }, { repository: "acme/web", issues: 1 }] } }));
    expect(acts()).toEqual([]);
    expect(note()).toBe("2 issues wait for someone who may start tasks in acme/platform and acme/web.");
  });

  it("promises no pause to someone who may not pause, and leaves the strong button to what needs the viewer", async () => {
    await page(fresh({ mayControl: undefined, needsYou: 1, steps: [{ number: 1, state: "now", members: [member(413), asks(414)] }],
      start: { issues: [{ repository: "acme/web", issue: 9 }], amountMicroUSD: 5_100_000 } }));
    expect([act("start")?.textContent, act("start")?.className]).toEqual(["Start 1 issue, up to $5.10", ""]);
    expect(note()).toBe("Each issue starts once the ones it waits for are done.");
  });

  it("offers nothing on a closed project", async () => {
    await page(short({ state: "closed", mayControl: true, paused: { by: "sam", at: AT } }));
    expect(acts()).toEqual([]);
    expect(note()).toBeUndefined();
  });
});

describe("a project that runs", () => {
  it("shows what is spent of the amount, and Pause project", async () => {
    await page(going());
    expect(text(app.querySelector(".project-amount"))).toBe("Spent $9.55 of $35.70");
    const bar = app.querySelector<HTMLElement>(".project-amount .meter-bar");
    expect(bar?.style.getPropertyValue("--fill")).toBe("27%");
    expect(bar?.getAttribute("aria-hidden")).toBe("true");
    expect(bar?.dataset.level).toBeUndefined();
    expect(app.querySelector(".project-cost")).toBeNull();
    expect([act("pause")?.textContent, act("pause")?.className]).toEqual(["Pause project", ""]);
    expect(note()).toBeUndefined();
  });

  it("marks the amount bar warn from 80% and over when spent or used up", async () => {
    await page(going({ amount: { approvedMicroUSD: 10_000_000, spentMicroUSD: 8_000_000, leftMicroUSD: 2_000_000 } }));
    expect(app.querySelector<HTMLElement>(".project-amount .meter-bar")?.dataset.level).toBe("warn");

    await page(going({ amount: { approvedMicroUSD: 10_000_000, spentMicroUSD: 10_000_000, leftMicroUSD: 0 } }));
    expect(app.querySelector<HTMLElement>(".project-amount .meter-bar")?.dataset.level).toBe("over");

    await page(short());
    expect(app.querySelector<HTMLElement>(".project-amount .meter-bar")?.dataset.level).toBe("over");
  });

  it("guards against zero approvedMicroUSD in the amount bar", async () => {
    await page(going({ amount: { approvedMicroUSD: 0, spentMicroUSD: 0, leftMicroUSD: 0 } }));
    expect(app.querySelector<HTMLElement>(".project-amount .meter-bar")?.style.getPropertyValue("--fill")).toBe("0%");
  });

  it("offers no pause once nothing is left to hold back, and says who can pause to someone who may not", async () => {
    await page(going({ pending: undefined }));
    expect(acts()).toEqual(["start"]);
    await page(going({ mayControl: undefined, start: undefined, notStarted: undefined }));
    expect(acts()).toEqual([]);
    expect(text(app.querySelector(".project-footer"))).toBe("Someone who may start tasks in acme/platform can pause this project.");
  });

  it("keeps the amount beside the members someone cannot see, and says no longer that the cost is withheld", async () => {
    await page(going({ restricted: 2, costMicroUSD: undefined }));
    expect(text(app.querySelector(".project-footer"))).toBe("2 members you cannot see");
  });

  it("says who paused it and when, and starts nothing until it is resumed", async () => {
    await page(going({ paused: { by: "sam", at: AT } }));
    expect(text(app.querySelector(".project-paused"))).toBe(`Paused by @sam · ${absoluteTime(AT, Date.parse(AT))}`);
    expect(app.querySelector(".project-paused time")?.getAttribute("datetime")).toBe(AT);
    expect(acts()).toEqual(["resume"]);
    expect(act("resume")?.textContent).toBe("Resume project");
    expect(text(app.querySelector(".project-unstarted .project-start-note"))).toBe("Once the project is resumed, you can start 1 issue, up to $5.10.");

    await page(going({ paused: { by: "sam", at: AT }, mayControl: undefined, start: undefined, notStarted: undefined }));
    expect(acts()).toEqual([]);
    expect(note()).toBe("Nothing new starts until someone who may start tasks in acme/platform resumes it.");
  });

  it("gathers what is not started under one button, each issue without a word the heading says", async () => {
    await page(going({ start: { issues: [{ repository: "acme/platform", issue: 420 }], amountMicroUSD: 5_100_000, others: [{ repository: "acme/infra", issues: 2 }] },
      notStarted: [member(420), member(421, { reason: "stopped", status: { kind: "failed", icon: "✗", text: "Its change was reverted" } })] }));
    const group = app.querySelector<HTMLElement>(".project-unstarted")!;
    expect(text(group.querySelector("h2"))).toBe("Not started");
    expect([...group.querySelectorAll("button")].map(text)).toEqual(["Start 1 issue, up to $5.10"]);
    expect(act("start")?.className).toBe("primary");
    expect(text(group.querySelector(".project-start-note"))).toBe("2 more wait for someone who may start tasks in acme/infra.");
    expect([...group.querySelectorAll<HTMLElement>(".project-card")].map(text)).toEqual(["platform#420 ↗Part 420", "platform#421 ↗Part 421 Its change was reverted"]);
    // It stands after the steps.
    expect(app.querySelector(".project-steps")!.compareDocumentPosition(group) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it("lists what was added since though nothing else is left", async () => {
    await page(going({ steps: [] }));
    expect(app.querySelector(".project-empty")).toBeNull();
    expect(app.querySelectorAll(".project-unstarted .project-card")).toHaveLength(1);
  });

  it("draws an hourglass on whatever waits for the project, and no fill", async () => {
    await page(going({ steps: [{ number: 1, state: "now", members: [waits(1, "paused", "Paused by @sam"), waits(2, "amount", "$1.20 of $35.70 left"),
      waits(3, "tomorrow", "Starts tomorrow: today's 30 tasks are used"), waits(4, "next", "Next in line")] }] }));
    expect(app.querySelectorAll(".project-steps .project-card[data-held] .icon-hourglass")).toHaveLength(4);
    expect(app.querySelectorAll(".project-unstarted .project-card[data-held]")).toHaveLength(0);
  });
});

describe("a project whose amount is used up", () => {
  it("asks first for more, with Stop here beside it", async () => {
    await page(short());
    const need = app.querySelector<HTMLElement>(".project-needs > li")!;
    expect([text(need.querySelector(".project-need-ask")), text(need.querySelector(".project-need-why"))]).toEqual(["The amount is used up", "$1.20 of $35.70 left · 3 issues wait for more"]);
    expect([...need.querySelectorAll("button")].map((b) => [b.textContent, b.className])).toEqual([["Add $15.30", "primary"], ["Stop here", ""]]);
  });

  it("says who can add to it to someone who may not", async () => {
    await page(short({ mayControl: undefined, needsYou: 0 }));
    expect(acts()).toEqual([]);
    expect(app.querySelector(".project-needs")).toBeNull();
    expect(note()).toBe("The amount is used up: $1.20 of $35.70 left. It takes someone who may start tasks in acme/platform to add to it.");
  });

  it("asks before it stops, and says what goes and what stays", async () => {
    const b = broker([short(), fresh()]);
    await page(b);
    act("stop")!.click();
    const box = app.querySelector<HTMLElement>(".confirm-box")!;
    expect(text(box.querySelector("strong"))).toBe("Stop the project here?");
    expect(text(box.querySelector(".confirm-box-what"))).toBe("Running work finishes. 3 issues go back to not started, and the $1.20 left is gone: a later Start brings its own amount.");
    expect(b.sent).toEqual([]);
    const yes = box.querySelector<HTMLButtonElement>('[data-act="confirm-box-confirm"]')!;
    expect([yes.textContent, yes.className]).toEqual(["Stop here", "destructive"]);
    yes.click();
    await vi.waitFor(() => expect(said()[0]).toBe("Stopped. Running work finishes, and nothing else starts."));
    expect(b.sent).toEqual([{ path: `/api/projects/${ID}/stop`, body: {} }]);
    expect(acts()).toEqual(["start"]);
  });
});

describe("a press", () => {
  const settle = () => new Promise((done) => setTimeout(done));

  it.each([
    ["start", fresh(), { issues: [{ repository: "acme/platform", issue: 413 }, { repository: "acme/web", issue: 9 }], amountMicroUSD: 10_200_000 },
      "Starting…", "Started 2 issues, up to $10.20. The first tasks appear within a few minutes."],
    ["add", short(), { amountMicroUSD: 15_300_000, approvedMicroUSD: 35_700_000 }, "Adding…", "Added $15.30. What waited for it starts on its own."],
    ["pause", going(), {}, "Pausing…", "Paused. Running work goes on, and nothing new starts."],
    ["resume", going({ paused: { by: "sam", at: AT } }), {}, "Resuming…", "Resumed. Each issue starts when its turn comes."],
  ] as const)("%s sends what the page showed, once, and says what came of it", async (name, before, body, doing, done) => {
    let answer = (_: Response) => {};
    const b = broker([before, going({ pending: 2 })], [() => new Promise<Response>((ok) => { answer = ok; })]);
    await page(b);
    const pressed = act(name)!;
    pressed.focus();
    pressed.click();
    pressed.click();
    await settle();
    expect([pressed.textContent, pressed.disabled, pressed.getAttribute("aria-busy")]).toEqual([doing, true, "true"]);
    answer(json({}));
    await vi.waitFor(() => expect(said().join("")).toBe(done));
    expect(b.sent).toEqual([{ path: `/api/projects/${ID}/${name}`, body }]);
    // The focus is on what was said, never on the button that took the place of the one pressed.
    expect(document.activeElement?.textContent).toBe(done);
    expect(app.querySelector(".project-said:not(:empty)")?.getAttribute("role")).toBe("status");
  });

  it("says in the group what came of a Start there, and in its place once the group is gone", async () => {
    for (const left of [[member(7, { repository: "acme/infra" })], undefined]) {
      await page(broker([going(), going({ start: undefined, notStarted: left })]));
      act("start")!.click();
      await vi.waitFor(() => expect(said()).toEqual(["", "Started 1 issue, up to $5.10. The first tasks appear within a few minutes."]));
      expect(!!app.querySelector(".project-unstarted .project-said")).toBe(!!left);
    }
  });

  it("says what to do next when it is refused, and shows the project as it is now", async () => {
    const b = broker([fresh(), fresh({ start: { issues: [{ repository: "acme/platform", issue: 413 }], amountMicroUSD: 5_100_000 } })], [() => json({ error: "project_changed" }, 409)]);
    await page(b);
    act("start")!.focus();
    act("start")!.click();
    await vi.waitFor(() => expect(said()[0]).toBe("The project has changed since this page was read. Look at it again, then press once more."));
    expect(act("start")?.textContent).toBe("Start 1 issue, up to $5.10");
    expect(document.activeElement).toBe(app.querySelector(".project-said")); // a held Enter starts nothing unread
    expect(app.querySelector<HTMLElement>(".project-said")?.dataset.tone).toBe("error");
  });

  it("keeps the focus on the button when nothing changed, and lets it be pressed again", async () => {
    const b = broker([going()], [() => json({ error: "projects_unavailable" }, 503)]);
    await page(b);
    act("pause")!.focus();
    act("pause")!.click();
    await vi.waitFor(() => expect(said()[0]).toBe("The project cannot be changed right now. Retry: nothing is started or added twice."));
    expect([document.activeElement, act("pause")!.disabled, act("pause")!.textContent]).toEqual([act("pause"), false, "Pause project"]);
  });

  it("says a refused stop in its own box, which stays open", async () => {
    await page(broker([short()], [() => json({ error: "may_not_start" }, 403)]));
    act("stop")!.click();
    app.querySelector<HTMLButtonElement>('[data-act="confirm-box-confirm"]')!.click();
    await vi.waitFor(() => expect(text(app.querySelector(".confirm-box-error"))).toBe("Only someone who may start tasks in that repository may do this."));
    expect(said().join("")).toBe("");
  });
});

describe("a refresh of a project", () => {
  it("leaves the page alone while it asks, and while a press is on its way", async () => {
    const { fires, refresh } = manual();
    let answer = (_: Response) => {};
    await page(broker([short(), going({ pending: 7 }), going({ pending: 8 })], [() => new Promise<Response>((ok) => { answer = ok; })]), refresh);
    act("stop")!.click();
    const box = app.querySelector(".confirm-box")!;
    fires.at(-1)!();
    await vi.waitFor(() => expect(fires.length).toBeGreaterThan(1));
    expect(box.isConnected).toBe(true);
    box.querySelector<HTMLButtonElement>('[data-act="confirm-box-cancel"]')!.click();
    const add = act("add")!;
    add.click();
    const before = fires.length;
    fires.at(-1)!();
    await vi.waitFor(() => expect(fires.length).toBeGreaterThan(before));
    expect([add.isConnected, add.textContent]).toEqual([true, "Adding…"]);
    answer(json({}));
    await vi.waitFor(() => expect(add.isConnected).toBe(false));
  });

  it("never puts an older answer over a newer one", async () => {
    const { fires, refresh } = manual();
    let slow = (_: Response) => {};
    const reads = [() => Promise.resolve(json(fresh())), () => new Promise<Response>((ok) => { slow = ok; }), () => Promise.resolve(json(going()))];
    const get = ((input: RequestInfo | URL, init?: RequestInit) => init?.method === "POST" ? Promise.resolve(json({}))
      : String(input) === "/api/install" ? Promise.resolve(json({ unsafe: [] })) : reads.shift()!()) as typeof fetch;
    await mountProject(app, ID, get, undefined, refresh);
    fires.at(-1)!(); // a refresh that the press overtakes
    act("start")!.click();
    await vi.waitFor(() => expect(act("pause")).not.toBeNull());
    slow(json(fresh()));
    await vi.waitFor(() => expect(fires.length).toBeGreaterThan(1));
    expect(acts()).toEqual(["pause", "start"]);
  });

  it("clears what was said once the project moves on, and leaves the keyboard there", async () => {
    const { fires, refresh } = manual();
    await page(broker([going(), going({ paused: { by: "sam", at: AT } }), going()]), refresh);
    act("pause")!.focus();
    act("pause")!.click();
    await vi.waitFor(() => expect(said()[0]).toContain("Paused."));
    fires.at(-1)!();
    await vi.waitFor(() => expect(acts()).toEqual(["pause", "start"]));
    expect(said()).toEqual(["", ""]);
    expect(document.activeElement).toBe(app.querySelector(".project-said"));
  });
});
