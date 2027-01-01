// SPDX-License-Identifier: Apache-2.0

import { afterEach, describe, expect, it, vi } from "vitest";
import { mountWorkflows, type Stage, type Workflow } from "../src/workflows-page";

const stage = (role: string, over: Partial<Stage> = {}): Stage =>
  ({ role, model: "agent-default", effort: "high", tier: "standard", from: { model: "budget", effort: "agent" }, ...over });
const shipped = { description: "shipped", budget: "shipped", stepUp: "shipped", stages: "shipped" };
const implementer = stage("implementer", { checks: true, stallSteps: 80, from: { model: "budget", effort: "agent", checks: "shipped", search: "shipped" } });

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
// boxes are a workflow's stages as a person reads them: the column, then each line.
const boxes = (c: HTMLElement) => [...c.querySelectorAll<HTMLElement>(".stage")].map((s) =>
  [Number(s.style.getPropertyValue("--column")), ...[...s.querySelectorAll(".stage-box > *")].map((line) => line.textContent)]);

afterEach(() => { history.replaceState(null, "", "/"); });

describe("the Workflows page", () => {
  it("shows every workflow, the same stage always in the same column", async () => {
    const { app } = await page();
    expect(app.querySelector("h1")?.textContent).toBe("Workflows");
    expect([...app.querySelectorAll(".workflow h2")].map((h) => h.textContent)).toEqual(["quick", "standard", "careful", "thorough"]);
    expect(boxes(card(app, "quick"))).toEqual([[3, "Implementer", "standard model", "runs your checks"]]);
    expect(boxes(card(app, "standard"))).toEqual([[3, "Implementer", "standard model", "runs your checks"], [5, "Reviewer yours", "gemini-standard, medium", "2 rounds"]]);
    expect(boxes(card(app, "careful"))).toEqual([
      [1, "Planner yours", "light model, low", "splits into up to 4 parts"],
      [2, "Tests first", "standard model", "only where a repository asks"],
      [3, "Implementer", "frontier model", "with code search"],
      [4, "Judge", "light model", "checks the evidence, 2 rounds"],
      [5, "Reviewer", "standard model", "2 rounds"],
    ]);
    const dashed = [...app.querySelectorAll(".stage[data-asked]")];
    expect(dashed.map((s) => s.querySelector("strong")?.textContent)).toEqual(["Tests first"]);
  });

  it("marks what the platform wrote, once for a workflow of its own", async () => {
    const { app } = await page();
    const marks = (name: string) => [...card(app, name).querySelectorAll(".yours")].map((m) => m.parentElement!.textContent);
    expect(marks("quick")).toEqual([]);
    expect(marks("standard")).toEqual(["Reviewer yours"]);
    expect(marks("careful")).toEqual(["up to $13.60 yours", "Planned first. yours", "Planner yours"]);
    expect(card(app, "thorough").querySelectorAll(".yours")).toHaveLength(1);
    expect(card(app, "thorough").querySelector("h2 + .yours")).not.toBeNull();
    expect(app.querySelector(".workflow-legend")?.textContent).toBe("yours marks a setting from your platform's config. The rest comes with Maku.");
    const plain = await page({ workflows: answer().slice(0, 1) });
    expect(plain.app.querySelector(".workflow-legend")).toBeNull();
  });

  it("puts a role of the platform's own in the judge's column, and says when it runs after the reviewer", async () => {
    const { app } = await page();
    expect(boxes(card(app, "thorough"))).toEqual([
      [3, "Implementer", "standard model", "runs your checks"],
      [5, "Reviewer", "standard model", ""],
      [4, "security-reviewer", "gemini-standard", "your own role, read-only, after the reviewer"],
    ]);
    const look = await page({ workflows: [{ ...answer()[0], name: "look", stages: [stage("triager")] }] });
    expect(boxes(card(look.app, "look"))).toEqual([[3, "triager", "standard model", ""]]); // Maku's own: it only reads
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

  it("says why it could not be read, and reads it again", async () => {
    const { app, get } = await page({ error: "stages_unavailable" }, 503);
    expect(app.querySelector(".fetch-error p")?.textContent).toBe("The workflows cannot be read right now.");
    app.querySelector<HTMLButtonElement>('button[data-act="retry"]')!.click();
    await vi.waitFor(() => expect(get.mock.calls.filter(([path]) => String(path) === "/api/workflows")).toHaveLength(2));
  });
});
