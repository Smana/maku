// SPDX-License-Identifier: Apache-2.0

import { readFileSync } from "node:fs";
import { join } from "node:path";
import { afterEach, describe, expect, it, vi } from "vitest";
import { mountWorkflows, type Stage, type Workflow } from "../src/workflows-page";

const stage = (role: string, over: Partial<Stage> = {}): Stage =>
  ({ role, model: "agent-default", effort: "high", tier: "standard", from: { model: "budget", effort: "agent" }, ...over });
const shipped = { description: "shipped", budget: "shipped", stepUp: "shipped", stages: "shipped" };
const implementer = stage("implementer", { checks: true, stallSteps: 80, from: { model: "budget", effort: "agent", checks: "shipped",
  search: "shipped", stall: "shipped", stallSteps: "shipped", judge: "shipped" } });

// A platform that changed two settings of standard, more of careful, and wrote a workflow of its own.
const answer = (): Workflow[] => [
  { name: "quick", description: "One implementer.", ceilingUSD: 5.1, stepUp: "standard", stepUpCeilingUSD: 5.1, from: shipped, stages: [implementer] },
  { name: "standard", description: "An implementer and a reviewer.", ceilingUSD: 5.1, stepUp: "careful", stepUpCeilingUSD: 13.6, from: shipped,
    defaultIn: ["acme/docs", "acme/web"],
    stages: [implementer, stage("reviewer", { model: "gemini-standard", effort: "medium", rounds: 2, tier: "frontier", privateModel: "tier-frontier",
      from: { model: "yours", effort: "yours", maxRounds: "shipped" } })] },
  { name: "careful", description: "Planned first.", ceilingUSD: 13.6, from: { ...shipped, budget: "yours", description: "yours" }, defaultIn: ["acme/api"],
    stages: [
      stage("scoper", { model: "tier-light", effort: "low", maxParts: 4, from: { model: "yours", effort: "shipped", split: "shipped" } }),
      stage("tester", { when: "repository.testFirst", from: { model: "budget", effort: "agent", when: "shipped" } }),
      stage("implementer", { search: true, tier: "frontier", model: "tier-frontier", from: { model: "budget", effort: "agent", search: "shipped" } }),
      { role: "judge", model: "tier-light", rounds: 2, from: { judge: "shipped", maxRounds: "shipped" } },
      stage("reviewer", { rounds: 2 }),
    ] },
  { name: "thorough", description: "Two reviews.", ceilingUSD: 13.6, stepUp: "standard", stepUpCeilingUSD: 5.1,
    from: { description: "yours", budget: "yours", stepUp: "yours", stages: "yours" },
    stages: [implementer, stage("reviewer"), stage("security-reviewer", { model: "gemini-standard", from: { model: "yours", effort: "agent" } })] },
];

const page = async (body: unknown = { workflows: answer() }, status = 200) => {
  const app = document.createElement("div");
  document.body.replaceChildren(app);
  const get = vi.fn(async (path: RequestInfo | URL) =>
    String(path) === "/api/workflows" ? new Response(JSON.stringify(body), { status }) : new Response("{}", { status: 404 }));
  await mountWorkflows(app, get as unknown as typeof fetch);
  return { app, get };
};
const card = (app: HTMLElement, name: string) => app.querySelector<HTMLElement>(`.workflow[data-workflow="${name}"]`)!;
// seen is the text of e that is on the screen (excluding screen-reader-only text and decorative step badges).
const seen = (e: Element) => {
  const c = e.cloneNode(true) as Element;
  c.querySelectorAll(".sr-only, .stage-step").forEach((x) => x.remove());
  return c.textContent;
};
// boxes are a workflow's stages in execution order: step number, title, model/effort, and what it does.
const boxes = (c: HTMLElement) => [...c.querySelectorAll<HTMLElement>(".stage")].map((s) => [
  Number(s.querySelector(".stage-step")?.textContent),
  seen(s.querySelector(".stage-box strong")!),
  s.querySelector(".stage-meta")?.textContent ?? "",
  s.querySelector(".stage-does")?.textContent ?? "",
]);

afterEach(() => { history.replaceState(null, "", "/"); });

describe("the Workflows page", () => {
  it("shows every workflow's stages in execution order with step badges and arrows between consecutive steps", async () => {
    const { app } = await page();
    expect(app.querySelector("h1")?.textContent).toBe("Workflows");
    expect([...app.querySelectorAll(".workflow h2")].map((h) => h.textContent)).toEqual(["quick", "standard", "careful", "thorough"]);
    expect(boxes(card(app, "quick"))).toEqual([[1, "Implementer", "standard model", "runs your checks"]]);
    expect(boxes(card(app, "standard"))).toEqual([
      [1, "Implementer", "standard model", "runs your checks"],
      [2, "Reviewer yours", "gemini-standard · medium effort", "2 rounds"],
    ]);
    expect(boxes(card(app, "careful"))).toEqual([
      [1, "Planner yours", "light model · low effort", "splits into up to 4 parts"],
      [2, "Tests first", "standard model", "only where a repository asks"],
      [3, "Implementer", "frontier model", "with code search"],
      [4, "Judge", "light model", "checks the evidence, 2 rounds"],
      [5, "Reviewer", "standard model", "2 rounds"],
    ]);
    expect(card(app, "quick").querySelectorAll(".stage-arrow")).toHaveLength(0);
    expect(card(app, "standard").querySelectorAll(".stage-arrow")).toHaveLength(1);
    expect(card(app, "careful").querySelectorAll(".stage-arrow")).toHaveLength(4);
    for (const a of app.querySelectorAll(".stage-arrow")) {
      expect(a.getAttribute("aria-hidden")).toBe("true");
    }
    const dashed = [...app.querySelectorAll(".stage[data-asked]")];
    expect(dashed.map((s) => seen(s.querySelector("strong")!))).toEqual(["Tests first"]);
  });

  it("marks what the platform wrote, once for a workflow of its own", async () => {
    const { app } = await page();
    const marks = (name: string) => [...card(app, name).querySelectorAll(".yours")].map((m) => seen(m.parentElement!));
    expect(marks("quick")).toEqual([]);
    expect(marks("standard")).toEqual(["Reviewer yours"]);
    expect(marks("careful")).toEqual(["up to $13.60 yours", "Planned first. yours", "Planner yours"]);
    expect(card(app, "thorough").querySelectorAll(".yours")).toHaveLength(1);
    expect(card(app, "thorough").querySelector("h2 + .yours")).not.toBeNull();
    expect(app.querySelector(".workflow-legend")?.textContent).toBe("yours marks a setting from your platform's config. The rest comes with Maku.");
    const plain = await page({ workflows: answer().slice(0, 1) });
    expect(plain.app.querySelector(".workflow-legend")).toBeNull();
  });

  it("renders custom roles in their exact execution position as read-only roles", async () => {
    const { app } = await page();
    expect(boxes(card(app, "thorough"))).toEqual([
      [1, "Implementer", "standard model", "runs your checks"],
      [2, "Reviewer", "standard model", ""],
      [3, "security-reviewer", "gemini-standard", "your own role, read-only"],
    ]);
    expect([...card(app, "thorough").querySelectorAll<HTMLElement>(".stage")].map((s) => s.dataset.role)).toEqual([
      "implementer", "reviewer", "security-reviewer",
    ]);
    const look = await page({ workflows: [{ ...answer()[0], name: "look", stages: [stage("triager")] }] });
    expect(boxes(card(look.app, "look"))).toEqual([[1, "triager", "standard model", ""]]); // Maku's own: it only reads
  });

  it("renders an 8-step custom workflow in exact execution order 1..8 with arrows between consecutive steps", async () => {
    const roles = ["scoper", "tester", "implementer", "judge", "reviewer", "security-reviewer", "docs-reviewer", "release-checker"];
    const custom: Workflow = {
      name: "deep-audit",
      description: "Eight-stage pipeline.",
      ceilingUSD: 25,
      from: { description: "yours", budget: "yours", stepUp: "yours", stages: "yours" },
      stages: roles.map((r) => stage(r)),
    };
    const { app } = await page({ workflows: [custom] });
    const stages = [...card(app, "deep-audit").querySelectorAll<HTMLElement>(".stage")];
    expect(stages).toHaveLength(8);
    expect(stages.map((s) => s.dataset.role)).toEqual(roles);
    expect(stages.map((s) => s.querySelector(".stage-step")?.textContent)).toEqual(["1", "2", "3", "4", "5", "6", "7", "8"]);
    expect(stages.map((s) => s.querySelector(".stage-step")?.getAttribute("aria-hidden"))).toEqual(Array(8).fill("true"));
    expect(stages.map((s) => s.querySelector(".stage-arrow") !== null)).toEqual([true, true, true, true, true, true, true, false]);
  });

  it("points to the next workflow, says it when that is not the one below, and nothing when a person takes over", async () => {
    const { app } = await page();
    const next = [...app.querySelectorAll(".workflow-next")];
    expect(next.map((n) => [n.querySelector('[aria-hidden="true"]')?.textContent, n.querySelector(".sr-only")?.textContent])).toEqual([
      ["if it fails", "If it fails, moves to standard once, up to $5.10"],
      ["if it fails", "If it fails, moves to careful once, up to $13.60"],
    ]);
    expect(next.map((n) => (n.nextElementSibling as HTMLElement).dataset.workflow)).toEqual(["standard", "careful"]);
    expect(card(app, "careful").querySelector(".workflow-elsewhere")).toBeNull();
    expect(card(app, "thorough").querySelector(".workflow-elsewhere")?.textContent).toBe("If it fails, moves to standard once, up to $5.10");
  });

  it.each<[string, Partial<Workflow>, string, string | undefined]>([
    ["the step up it set itself", { from: { ...shipped, stepUp: "yours" } }, "if it fails yours", undefined],
    ["a step up over the one below", { stepUp: "careful", stepUpCeilingUSD: 13.6, from: { ...shipped, stepUp: "yours" } }, "", "If it fails, moves to careful once, up to $13.60 yours"],
    ["the older form, one workflow for both reasons", { stepUp: undefined, escalation: { outOfBudget: "standard", notConverged: "standard" },
      from: { ...shipped, "escalation.outOfBudget": "yours", "escalation.notConverged": "yours" } }, "if it runs out of budget or rounds yours", undefined],
    ["the older form, for one reason", { stepUp: undefined, escalation: { outOfBudget: "standard" }, from: { ...shipped, "escalation.outOfBudget": "yours" } },
      "", "If it runs out of budget, moves to standard once yours"],
  ])("says where a failed task goes: %s", async (_, over, short, sentence) => {
    const [quick, standard] = answer();
    const { app } = await page({ workflows: [{ ...quick, ...over }, { ...standard, stepUp: undefined }] });
    expect(app.querySelector('.workflow-next [aria-hidden="true"]')?.textContent ?? "").toBe(short);
    expect(card(app, "quick").querySelector(".workflow-elsewhere")?.textContent).toBe(sentence);
  });

  it("says how each one has done under its stages, and over which repositories", async () => {
    const results = { tasks: 93, merged: 57, steppedUp: 36, steppedUpTo: "careful" };
    const [quick, standard, careful, thorough] = answer();
    const { app } = await page({ workflows: [{ ...quick, results: { tasks: 0, merged: 0 } }, { ...standard, results }, careful, { ...thorough, results }] });
    const under = (name: string) => [...card(app, name).children].map((c) => `${c.className}: ${seen(c)}`).slice(2, -1);
    expect(under("quick")).toEqual(["workflow-results: No task has ended in it yet."]);
    expect(under("standard")).toEqual(["workflow-results: 57 of 93 merged (61%), 36 more moved on to careful."]);
    expect(under("careful")).toEqual([]); // the factory did not say
    expect(under("thorough").map((l) => l.split(":")[0])).toEqual(["workflow-results", "workflow-elsewhere"]);
    expect(app.querySelector(".workflow-legend")?.textContent).toMatch(/ The rest comes with Maku\. Results cover the repositories you can read\.$/);
    const plain = await page({ workflows: [{ ...quick, results }] });
    expect(plain.app.querySelector(".workflow-legend")?.textContent).toBe("Results cover the repositories you can read.");
  });

  it("names where a workflow is the default: a link to the one repository, a list of several", async () => {
    const { app } = await page();
    const links = (name: string) => [...card(app, name).querySelectorAll<HTMLAnchorElement>(".workflow-top a")].map((a) => [a.textContent, a.getAttribute("href")]);
    expect(links("careful")).toEqual([["Default in acme/api", "/policies/acme/api"]]);
    expect(card(app, "standard").querySelector("summary")?.textContent).toBe("Default in 2 repositories");
    expect(links("standard")).toEqual([["acme/docs", "/policies/acme/docs"], ["acme/web", "/policies/acme/web"]]);
    expect(card(app, "quick").querySelector(".workflow-default")).toBeNull();
  });

  it("says when triage chooses the stages", async () => {
    const { app } = await page({ workflows: [{ name: "ours", ceilingUSD: 5.1, from: { description: "yours", budget: "yours", stepUp: "yours", stages: "yours" } }] });
    expect(card(app, "ours").textContent).toContain("Triage chooses its stages for each task.");
    expect(card(app, "ours").querySelector(".workflow-line")).toBeNull();
  });

  it("renders a decorative SVG chevron on every stage box", async () => {
    const { app } = await page();
    const stageBoxes = [...app.querySelectorAll(".stage-box")];
    expect(stageBoxes.length).toBeGreaterThan(0);
    for (const b of stageBoxes) {
      const chev = b.querySelector("strong > svg.stage-chevron");
      expect(chev).not.toBeNull();
      expect(chev?.getAttribute("aria-hidden")).toBe("true");
    }
  });

  it("slugifies workflow names in panel ids and aria-controls", async () => {
    const { app } = await page({ workflows: [{ ...answer()[0], name: "My Custom / Flow (v2)" }] });
    const c = card(app, "My Custom / Flow (v2)");
    const p = c.querySelector<HTMLElement>(".stage-panel")!;
    const b = c.querySelector<HTMLElement>(".stage-box")!;
    expect(p.id).toBe("stage-of-my-custom-flow-v2");
    expect(b.getAttribute("aria-controls")).toBe(p.id);
    expect(p.id).not.toMatch(/\s/);
  });

  it("does not duplicate Judge in the Judge stage box", async () => {
    const { app } = await page({ workflows: [{
      ...answer()[0], name: "judged",
      stages: [{ role: "judge", model: "judge", judge: "evidence", rounds: 2, from: { judge: "shipped", maxRounds: "shipped" } }],
    }] });
    expect(boxes(card(app, "judged"))).toEqual([[1, "Judge", "", "checks the evidence, 2 rounds"]]);
    expect(card(app, "judged").querySelector(".stage-meta")).toBeNull();
  });

  it("sets a name and a description as text", async () => {
    const hostile = '<img src="x" onerror="alert(1)">';
    const { app } = await page({ workflows: [{ ...answer()[0], description: hostile, stages: [stage(hostile)] }] });
    expect(app.querySelector(".workflow img")).toBeNull();
    expect(app.querySelector(".workflow-what")?.textContent).toBe(hostile);
  });

  it("goes to the workflow its address names", async () => {
    history.replaceState(null, "", "/workflows?workflow=careful");
    const scroll = vi.fn();
    Element.prototype.scrollIntoView = scroll;
    const { app } = await page();
    expect([...app.querySelectorAll<HTMLElement>(".workflow[data-linked]")].map((c) => c.dataset.workflow)).toEqual(["careful"]);
    expect(scroll.mock.contexts).toEqual([card(app, "careful")]);
  });

  it("shows an empty state when there are no workflows", async () => {
    const { app } = await page({ workflows: [] });
    expect(app.querySelector(".empty-state h2")?.textContent).toBe("No workflows to show.");
    expect(app.querySelector(".empty-state p")?.textContent).toBe("No configured workflows are visible for your repositories.");
    expect(app.querySelector(".workflow")).toBeNull();
  });

  it("says why it could not be read, and reads it again", async () => {
    const { app, get } = await page({ error: "stages_unavailable" }, 503);
    expect(app.querySelector(".fetch-error p")?.textContent).toBe("The workflows cannot be read right now.");
    app.querySelector<HTMLButtonElement>('button[data-act="retry"]')!.click();
    await vi.waitFor(() => expect(get.mock.calls.filter(([path]) => String(path) === "/api/workflows")).toHaveLength(2));
  });
});

describe("a stage's settings", () => {
  const box = (app: HTMLElement, workflow: string, role: string) => card(app, workflow).querySelector<HTMLButtonElement>(`.stage-box[data-stage="${role}"]`)!;
  const panel = (app: HTMLElement, workflow: string) => card(app, workflow).querySelector<HTMLElement>(".stage-panel")!;
  // rows are the open settings as a person reads them: the name, the value, and where it comes from.
  const rows = (app: HTMLElement, workflow: string) => [...panel(app, workflow).querySelectorAll(".stage-settings > div")].map((r) => [...r.children].map((x) => x.textContent));

  it("opens under its row, and says where each setting comes from", async () => {
    const { app } = await page();
    const reviewer = box(app, "standard", "reviewer");
    const srText = (() => { const c = reviewer.cloneNode(true) as Element; c.querySelectorAll('[aria-hidden="true"]').forEach((x) => x.remove()); return c.textContent; })();
    expect(srText).toMatch(/^Reviewer in standard yours/); // which one, for a screen reader
    expect([reviewer.getAttribute("aria-expanded"), panel(app, "standard").hidden]).toEqual(["false", true]);
    reviewer.click();
    expect([reviewer.getAttribute("aria-expanded"), panel(app, "standard").hidden]).toEqual(["true", false]);
    expect(reviewer.getAttribute("aria-controls")).toBe(panel(app, "standard").id);
    expect(panel(app, "standard").querySelector("h3")?.textContent).toBe("Reviewer in standard");
    expect(rows(app, "standard")).toEqual([
      ["Model", "gemini-standard", "yours"],
      ["On private code", "tier-frontier", "providers read public code only"],
      ["Effort", "medium", "yours"],
      ["Rounds", "2", "shipped"],
    ]);
  });

  it.each<[string, string, string[][]]>([
    ["quick", "implementer", [["Model", "standard model (agent-default)", "follows the budget"], ["Effort", "high", "the agent's own"], ["Your checks", "on", "shipped"],
      ["Code search", "off", "shipped"], ["If it stalls", "ends after 80 steps without a commit", "shipped"], ["Judge", "none", "shipped"]]],
    ["careful", "scoper", [["Model", "light model (tier-light)", "yours"], ["Effort", "low", "shipped"], ["Splits", "into up to 4 parts", "shipped"]]],
    ["careful", "tester", [["Model", "standard model (agent-default)", "follows the budget"], ["Effort", "high", "the agent's own"], ["Runs", "only where a repository asks", "shipped"]]],
    ["careful", "judge", [["Model", "light model (tier-light)", "shipped"], ["Rounds", "2", "shipped"]]],
  ])("shows every setting of the %s %s", async (workflow, role, want) => {
    const { app } = await page();
    box(app, workflow, role).click();
    expect(rows(app, workflow)).toEqual(want);
  });

  it("says a stall rule is the platform's when its number of steps is, and what a setting turned off means", async () => {
    const from = { ...implementer.from, checks: "yours", stallSteps: "yours" };
    const { app } = await page({ workflows: [{ ...answer()[0], stages: [stage("scoper", { from: { split: "yours" } }), { ...implementer, checks: false, stallSteps: 0, from }] }] });
    box(app, "quick", "implementer").click();
    expect(rows(app, "quick").filter((r) => r[2] === "yours")).toEqual([["Your checks", "off", "yours"], ["If it stalls", "goes on", "yours"]]);
    box(app, "quick", "scoper").click();
    expect(rows(app, "quick")).toEqual([["Splits", "never", "yours"]]);
  });

  it("says where to change one, on a page of the docs that has it", async () => {
    const { app } = await page();
    box(app, "careful", "reviewer").click();
    expect(panel(app, "careful").querySelector(".stage-change")?.textContent).toBe("To change a setting, write it under Factory.spec.workflows.careful in your platform's config. Docs ↗");
    expect(panel(app, "careful").querySelector("a")?.getAttribute("href")).toBe("https://maku.build/docs/reference/config/#change-a-shipped-workflow");
    expect(readFileSync(join(__dirname, "../../website/content/docs/reference/config.md"), "utf8")).toContain("\n## Change a shipped workflow\n");
  });

  it("keeps one stage open in each workflow, and the last one in the address", async () => {
    history.replaceState(null, "", "/workflows");
    const { app } = await page();
    const open = () => [...app.querySelectorAll<HTMLElement>('.stage-box[aria-expanded="true"]')].map((b) => b.dataset.stage);
    const linked = () => [...app.querySelectorAll<HTMLElement>(".workflow[data-linked]")].map((c) => c.dataset.workflow);
    box(app, "careful", "scoper").click();
    box(app, "careful", "judge").click();
    expect([open(), linked(), location.search]).toEqual([["judge"], ["careful"], "?workflow=careful&stage=judge"]);
    box(app, "quick", "implementer").click();
    expect([open(), linked(), location.search]).toEqual([["implementer", "judge"], ["quick"], "?workflow=quick&stage=implementer"]);
    box(app, "quick", "implementer").click();
    expect([open(), linked(), location.search]).toEqual([["judge"], [], ""]);
    expect(panel(app, "quick").hidden).toBe(true);
  });

  it("opens the stage its address names", async () => {
    history.replaceState(null, "", "/workflows?workflow=careful&stage=reviewer");
    const { app } = await page();
    expect(panel(app, "careful").querySelector("h3")?.textContent).toBe("Reviewer in careful");
    expect(document.activeElement).toBe(box(app, "careful", "reviewer"));
    expect(location.search).toBe("?workflow=careful&stage=reviewer");
  });
});
