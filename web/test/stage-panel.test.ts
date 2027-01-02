// SPDX-License-Identifier: Apache-2.0

import { readFileSync } from "node:fs";
import { join } from "node:path";
import { afterEach, describe, expect, it, vi } from "vitest";
import { agentPrompt, stagePanel } from "../src/stage-panel";
import { estimateWords, modelOptionLabel, type Choices, type Estimate } from "../src/stage-settings";
import { mountWorkflows, type Stage, type Workflow } from "../src/workflows-page";

const stage = (role: string, over: Partial<Stage> = {}): Stage =>
  ({ role, model: "agent-default", effort: "high", tier: "standard", from: { model: "budget", effort: "agent" }, ...over });
const scoper = stage("scoper", { maxParts: 4, from: { model: "budget", effort: "agent", split: "shipped" } });
const tester = stage("tester", { when: "repository.testFirst", from: { model: "budget", effort: "agent", when: "shipped" } });
const implementer = stage("implementer", { checks: true, stallSteps: 80,
  from: { model: "budget", effort: "agent", checks: "shipped", search: "shipped", stall: "shipped", stallSteps: "shipped" } });
const alone = { ...implementer, from: { ...implementer.from, judge: "shipped" } }; // it has no judge
const judge: Stage = { role: "judge", model: "tier-light", rounds: 2, from: { judge: "shipped", maxRounds: "shipped" } };
const reviewer = stage("reviewer", { rounds: 2, from: { model: "budget", effort: "agent", maxRounds: "shipped" } });
// A reviewer the platform put on another model, with another effort.
const mine: Stage = { ...reviewer, model: "gemini-standard", effort: "medium", from: { model: "yours", effort: "yours", maxRounds: "shipped" } };

const careful = (...stages: Stage[]): Workflow =>
  ({ name: "careful", ceilingUSD: 13.6, from: { stages: "shipped" }, stages: stages.length ? stages : [scoper, tester, implementer, judge, mine] });
const choices: Choices = { models: ["agent-default", "tier-light", "gemini-standard"], judges: ["tier-light", "tier-standard"] };
const MODEL_OPTIONS = ["agent-default — coding agent's default", "tier-light — light tier (fastest)", "gemini-standard"];
const JUDGE_OPTIONS = ["tier-light — light tier (fastest)", "tier-standard — standard tier (balanced)"];
const TIER_LIGHT_OPT = "tier-light — light tier (fastest)";
const ENTRY = "workflows:\n  careful:\n    models: {reviewer: tier-light}\n    effort: {reviewer: medium}\n";

interface Body { workflow: string; changes: Record<string, Record<string, unknown>> }
const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });
const refusal = (...lines: string[]) => json({ error: "invalid_definition", detail: lines.join("\n") }, 400);
// answers is what the factory says to a change: the entry, the workflow it makes and its estimate.
const answers = (after: Workflow, estimate: Partial<Estimate> = {}) => json({ workflow: "careful", last: 20, entry: ENTRY, after, estimate: { tasks: 20, ...estimate } });

// open is the page on a stage of w, with a broker that answers each change with answer.
async function open(
  role: string,
  w = careful(),
  answer: (body: Body) => Response | Promise<Response> = () => answers(w),
  opts: Choices = choices,
) {
  history.replaceState(null, "", `/workflows?workflow=${w.name}&stage=${role}`);
  const app = document.createElement("div"), sent: Body[] = [];
  document.body.replaceChildren(app);
  await mountWorkflows(app, (async (path: RequestInfo | URL, init?: RequestInit) => {
    if (String(path) === "/api/workflows") return json({ workflows: [w], choices: opts });
    if (String(path) !== "/api/workflows/dry-run") return json({}, 404);
    sent.push(JSON.parse(String(init?.body)) as Body);
    return answer(sent.at(-1)!);
  }) as typeof fetch);
  const panel = app.querySelector<HTMLElement>(".stage-panel")!;
  const control = (name: string) => panel.querySelector<HTMLSelectElement>(`select[aria-label^="${name}, "]`)!;
  const choose = (name: string, option: string) => {
    const s = control(name);
    s.value = [...s.options].find((o) => o.text === option)!.value;
    s.dispatchEvent(new Event("change"));
  };
  const button = (label: string) => [...panel.querySelectorAll("button")].find((b) => b.textContent === label && !b.hidden);
  return { app, panel, sent, control, choose, button, says: () => panel.querySelector('[role="status"]')!.textContent,
    box: (r: string) => app.querySelector<HTMLButtonElement>(`.stage-box[data-stage="${r}"]`)! };
}
// rows are the settings a person sees: the name, the value chosen or written, where it comes from, and why it is refused.
const rows = (panel: HTMLElement) => [...panel.querySelectorAll<HTMLElement>(".stage-settings > div:not([hidden])")].map((r) =>
  [r.querySelector("dt")!.textContent, r.querySelector("select")?.selectedOptions[0]?.text ?? r.querySelector("dd")!.textContent,
    ...[...r.querySelectorAll<HTMLElement>("dd ~ dd:not([hidden])")].map((d) => d.textContent)]);
const options = (s: HTMLSelectElement) => [...s.options].map((o) => o.text);

afterEach(() => {
  vi.clearAllTimers();
  vi.useRealTimers();
  Reflect.deleteProperty(navigator, "clipboard");
  document.body.replaceChildren();
  history.replaceState(null, "", "/");
  vi.unstubAllGlobals();
  document.querySelector(".signed-out")?.remove();
});

describe("a stage's controls", () => {
  it.each<[string, Workflow, [string, string[]][]]>([
    ["scoper", careful(), [["Model", ["standard model (agent-default)", ...MODEL_OPTIONS]], ["Effort", ["high", "low", "medium"]],
      ["Splits", ["never", "into up to 2 parts", "into up to 3 parts", "into up to 4 parts", "into up to 5 parts"]]]],
    ["tester", careful(), [["Model", ["standard model (agent-default)", ...MODEL_OPTIONS]], ["Effort", ["high", "low", "medium"]]]],
    ["implementer", careful(), [["Your checks", ["on", "off"]], ["Code search", ["on", "off"]]]],
    ["implementer", careful(alone, reviewer), [["Your checks", ["on", "off"]], ["Code search", ["on", "off"]],
      ["If it stalls", ["a stop after 80 steps", "nothing"]], ["Judge", ["none", ...JUDGE_OPTIONS]]]],
    ["judge", careful(), [["Model", ["no judge", ...JUDGE_OPTIONS]], ["Rounds", ["1", "2", "3", "4", "5"]]]],
    ["reviewer", careful(), [["Model", ["follow the budget (standard model)", ...MODEL_OPTIONS]], ["Effort", ["the agent's own", "low", "medium", "high"]],
      ["Rounds", ["0", "1", "2", "3", "4", "5"]]]],
  ])("offers what a workflow may set on a %s", async (role, w, want) => {
    const { panel } = await open(role, w);
    expect([...panel.querySelectorAll("select")].map((s) => [s.labels![0].textContent, options(s)])).toEqual(want);
    expect([...panel.querySelectorAll("select")].map((s) => s.getAttribute("aria-label"))).toEqual(
      want.map(([name]) => `${name}, ${panel.querySelector("h3")!.textContent}`)); // which one, for a screen reader
  });

  it("formats model dropdown options with backend modelLabels and built-in fallbacks while keeping exact alias values", async () => {
    expect(modelOptionLabel("agent-default")).toBe("agent-default — coding agent's default");
    expect(modelOptionLabel("tier-light")).toBe("tier-light — light tier (fastest)");
    expect(modelOptionLabel("tier-standard")).toBe("tier-standard — standard tier (balanced)");
    expect(modelOptionLabel("tier-frontier")).toBe("tier-frontier — frontier tier (most capable)");
    expect(modelOptionLabel("custom-model")).toBe("custom-model");
    expect(modelOptionLabel("gemini-standard", { "gemini-standard": "Gemini 2.5 Pro" })).toBe("gemini-standard — Gemini 2.5 Pro");

    const labelled: Choices = {
      ...choices,
      modelLabels: { "gemini-standard": "Gemini 2.5 Pro", "tier-light": "Claude Haiku" },
    };
    const cheaper = careful(scoper, tester, implementer, judge, { ...mine, model: "tier-light" });
    const t = await open("reviewer", careful(), () => answers(cheaper, { usdPerTask: -0.12 }), labelled);
    expect(options(t.control("Model"))).toEqual([
      "follow the budget (standard model)",
      "agent-default — coding agent's default",
      "tier-light — Claude Haiku",
      "gemini-standard — Gemini 2.5 Pro",
    ]);
    expect([...t.control("Model").options].map((o) => JSON.parse(o.value))).toEqual([
      "", "agent-default", "tier-light", "gemini-standard",
    ]);
    t.choose("Model", "tier-light — Claude Haiku");
    await vi.waitFor(() => expect(t.sent).toEqual([{ workflow: "careful", changes: { reviewer: { model: "tier-light" } } }]));
  });

  it.each<[string, Stage, string]>([
    ["its budget", implementer, "The model follows the budget: tiers.standard.model, for every workflow."],
    ["the platform", { ...implementer, from: { ...implementer.from, model: "yours" } }, "The model comes from models.implementer, under loops."],
  ])("says where to change an implementer's model that comes from %s", async (_, s, want) => {
    const { panel } = await open("implementer", careful(s, judge, reviewer));
    expect(panel.querySelector(".stage-note")?.textContent).toBe(want);
  });

  it("does not emit duplicate -from ids on read-only stage panels without tries", () => {
    const host = document.createElement("div");
    host.append(...stagePanel(careful(), "reviewer"));
    const withId = [...host.querySelectorAll("[id]")].map((e) => e.id);
    expect(withId).toEqual([]);
    expect(host.querySelectorAll(".stage-from").length).toBeGreaterThan(1);
  });

  it("offers the rounds, the parts and the efforts that the factory takes", async () => {
    const config = (file: string) => readFileSync(join(__dirname, "../../internal/factory/config", file), "utf8");
    expect(config("definition.go")).toContain("const MaxStageReviewRounds = 5\n");
    expect(config("config.go")).toMatch(/MaxContinuations += 5\n/);
    expect(config("shipped.go")).toContain("p.MaxParts < 1 || p.MaxParts > 5");
    expect(config("workflows.go")).toContain('[]string{"low", "medium", "high"}, effort)');
  });
});

describe("trying a change", () => {
  const cheaper = careful(scoper, tester, implementer, judge, { ...mine, model: "tier-light" });

  it("says what it does to the cost of a task, and gives the entry and agent prompt to copy", async () => {
    const writeText = vi.fn(async (_text: string) => {});
    Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
    const t = await open("reviewer", careful(), () => answers(cheaper, { usdPerTask: -0.12 }));
    expect(t.says()).toBe("Change a setting to see what it does to the cost of a task.");
    expect([t.panel.querySelector("pre")!.hidden, t.button("Copy careful"), t.button("Copy agent prompt")]).toEqual([true, undefined, undefined]);
    expect(t.panel.querySelector(".stage-change")?.textContent).toBe(
      "Nothing is saved here: to keep a change, put this entry under Factory.spec.workflows (replacing any careful entry), or paste the agent prompt into your coding agent. Docs ↗",
    );
    t.choose("Model", TIER_LIGHT_OPT);
    await vi.waitFor(() => expect(t.says()).toBe("About $0.12 less per task, if it uses as many tokens as in your last 20 tasks. This says nothing about quality."));
    expect(t.sent).toEqual([{ workflow: "careful", changes: { reviewer: { model: "tier-light" } } }]);
    expect(rows(t.panel)).toEqual([["Model", TIER_LIGHT_OPT, "was gemini-standard"], ["Effort", "medium", "yours"], ["Rounds", "2", "shipped"]]);
    expect([t.panel.querySelector("pre")!.hidden, t.panel.querySelector("pre")!.textContent]).toEqual([false, ENTRY]);
    vi.useFakeTimers();
    t.button("Copy careful")!.click();
    await vi.advanceTimersByTimeAsync(0);
    expect(writeText).toHaveBeenCalledWith(ENTRY);
    t.button("Copy agent prompt")!.click();
    await vi.advanceTimersByTimeAsync(0);
    expect(writeText).toHaveBeenCalledWith(agentPrompt("careful", ENTRY));
    const copiedPrompt = writeText.mock.calls.at(-1)![0];
    expect(copiedPrompt).toContain("`Factory.spec.workflows.careful`");
    expect(copiedPrompt).toContain("```yaml\n" + ENTRY.trimEnd() + "\n```");
    await vi.advanceTimersByTimeAsync(2000);
  });

  it("keeps the changes of each stage while the page is open, and drops one that is put back", async () => {
    const t = await open("reviewer", careful(), () => answers(cheaper));
    t.choose("Model", TIER_LIGHT_OPT);
    t.choose("Rounds", "1");
    t.box("scoper").click();
    t.choose("Splits", "never");
    await vi.waitFor(() => expect(t.sent.at(-1)).toEqual({ workflow: "careful",
      changes: { reviewer: { model: "tier-light", maxRounds: 1 }, scoper: { split: { maxParts: 1 } } } }));
    t.choose("Splits", "into up to 4 parts");
    await vi.waitFor(() => expect(t.sent.at(-1)!.changes).toEqual({ reviewer: { model: "tier-light", maxRounds: 1 } }));
    t.box("reviewer").click();
    expect(t.control("Model").selectedOptions[0].text).toBe(TIER_LIGHT_OPT);
    t.choose("Model", "gemini-standard");
    t.choose("Rounds", "2");
    await vi.waitFor(() => expect([t.says(), t.button("Copy careful")]).toEqual(["Change a setting to see what it does to the cost of a task.", undefined]));
    expect(t.sent.filter((b) => !Object.keys(b.changes).length)).toEqual([]); // nothing to ask
  });

  it("asks one question at a time, and copies nothing until its answer", async () => {
    const waiting: (() => void)[] = [];
    const t = await open("reviewer", careful(), (b) => new Promise((done) => waiting.push(() => done(answers(cheaper, { usdPerTask: -b.changes.reviewer.maxRounds! / 10 })))));
    t.choose("Rounds", "1");
    await vi.waitFor(() => expect(waiting).toHaveLength(1));
    t.choose("Rounds", "3");
    t.choose("Rounds", "4");
    waiting[0]();
    await vi.waitFor(() => expect(waiting).toHaveLength(2));
    expect(t.sent.map((b) => b.changes.reviewer)).toEqual([{ maxRounds: 1 }, { maxRounds: 4 }]);
    expect(t.button("Copy careful")?.disabled ?? true).toBe(true);
    expect(t.button("Copy agent prompt")?.disabled ?? true).toBe(true);
    waiting[1]();
    await vi.waitFor(() => expect(t.button("Copy careful")?.disabled).toBe(false));
    expect(t.button("Copy agent prompt")?.disabled).toBe(false);
    expect(t.says()).toMatch(/^About \$0\.40 less per task/);
  });

  it("puts a stage back to the shipped one, and yours again", async () => {
    const t = await open("reviewer", careful(), () => answers(careful(scoper, tester, implementer, judge, reviewer)));
    t.button("Back to shipped")!.click();
    await vi.waitFor(() => expect(rows(t.panel)).toEqual([
      ["Model", "follow the budget (standard model)", "was gemini-standard"], ["Effort", "the agent's own", "was medium"], ["Rounds", "2", "shipped"]]));
    expect(t.sent).toEqual([{ workflow: "careful", changes: { reviewer: { shipped: true } } }]);
    t.button("Keep yours")!.click();
    await vi.waitFor(() => expect(rows(t.panel).map((r) => r[1])).toEqual(["gemini-standard", "medium", "2"]));
    expect([t.sent.length, t.says()]).toEqual([1, "Change a setting to see what it does to the cost of a task."]);
    for (const [role, w] of [["scoper", careful()], ["reviewer", { ...careful(), from: { stages: "yours" } }]] as const) {
      expect((await open(role, w)).button("Back to shipped")).toBeUndefined(); // all Maku's, or all the platform's
    }
  });

  it("shows what the change makes, not what was chosen", async () => {
    const own = stage("security-reviewer", { model: "gemini-standard", from: { model: "yours", effort: "agent", maxRounds: "shipped" } });
    const t = await open("security-reviewer", careful(implementer, own, reviewer)); // its own entry, under roles, names the model
    t.choose("Model", "follow the budget (standard model)");
    await vi.waitFor(() => expect(t.says()).toBe("The same cost per task: this changes nothing in what runs."));
    expect(rows(t.panel)[0]).toEqual(["Model", "gemini-standard", "yours"]);
  });

  it("shows a judge that a change brings, and one that it takes away", async () => {
    const without = careful(alone, reviewer), having = careful(implementer, judge, reviewer);
    const t = await open("implementer", without, () => answers(having));
    t.choose("Judge", TIER_LIGHT_OPT);
    await vi.waitFor(() => expect(rows(t.panel).find((r) => r[0] === "Judge")).toEqual(["Judge", TIER_LIGHT_OPT, "was none"]));
    const u = await open("judge", having, () => answers(without));
    u.choose("Model", "no judge");
    await vi.waitFor(() => expect(rows(u.panel)).toEqual([["Model", "no judge", "was tier-light"]]));
    expect(u.sent).toEqual([{ workflow: "careful", changes: { judge: { judge: "none" } } }]);
  });

  it("shows a refusal in its own words, beside the setting it names", async () => {
    const line = "workflows.careful.stages: split needs meter.prices: a family's cap is in USD";
    const t = await open("scoper", careful(), () => refusal(line));
    t.choose("Splits", "into up to 2 parts");
    await vi.waitFor(() => expect(rows(t.panel).at(-1)).toEqual(["Splits", "into up to 2 parts", "was into up to 4 parts", line]));
    const splits = t.control("Splits");
    expect([splits.getAttribute("aria-invalid"), splits.getAttribute("aria-describedby")!.split(" ").map((id) => document.getElementById(id)!.textContent)])
      .toEqual(["true", ["was into up to 4 parts", line]]);
    expect([t.says(), t.button("Copy careful"), t.button("Copy agent prompt"), t.panel.querySelector(".stage-refusals")!.textContent]).toEqual(["Your platform's config would refuse this.", undefined, undefined, ""]);
    expect(t.button("Reset")?.classList.contains("btn-warn")).toBe(true);
    expect(t.control("Model").hasAttribute("aria-invalid")).toBe(false);
  });

  it.each([
    ["implementer", "workflows.careful: implementer.stall: a run with a judge always has the stall rule: set judge to none too", "If it stalls"],
    ["implementer", "workflows.careful.stages.implementer.judge: tier-light needs its price", "Judge"],
    ["reviewer", "workflows.careful.models.reviewer: \"tier-light\" is not a model alias", "Model"],
    ["reviewer", "workflows.careful.effort.reviewer \"max\" is low, medium or high", "Effort"],
    ["reviewer", "workflows.careful: reviewer.maxRounds must be 0..5, got 9", "Rounds"],
    ["reviewer", "workflows.careful: stages[1] (reviewer): maxRounds must be 0..5, got 9", undefined],
    ["reviewer", "workflows.careful: it is in the older form, a template or a loops row: write its stages to change more than a model or an effort", undefined],
    ["reviewer", "workflows.careful.models.security-reviewer: \"gone\" is not a model alias", undefined],
  ])("finds the setting of the %s that a refusal names: %s", async (role, line, want) => {
    const t = await open(role, careful(alone, reviewer), () => refusal("workflows.careful.budget: another problem", line));
    t.choose(role === "reviewer" ? "Rounds" : "Code search", role === "reviewer" ? "1" : "on");
    await vi.waitFor(() => expect(t.says()).toBe("Your platform's config would refuse this."));
    expect(rows(t.panel).filter((r) => r.at(-1) === line).map((r) => r[0])).toEqual(want ? [want] : []);
    expect([...t.panel.querySelectorAll(".stage-refusals li")].map((li) => li.textContent)).toEqual(["workflows.careful.budget: another problem", ...want ? [] : [line]]);
  });

  it("shows Estimating… while a dry-run request is in flight instead of stale results", async () => {
    const waiting: (() => void)[] = [];
    const t = await open("reviewer", careful(), (b) => new Promise((done) => waiting.push(() => done(answers(cheaper, { usdPerTask: -b.changes.reviewer.maxRounds! / 10 })))));
    t.choose("Rounds", "1");
    await vi.waitFor(() => expect(waiting).toHaveLength(1));
    expect(t.says()).toBe("Estimating…");
    expect(t.panel.querySelector(".stage-says")?.getAttribute("aria-busy")).toBe("true");
    waiting[0]();
    await vi.waitFor(() => expect(t.says()).toMatch(/^About \$0\.10 less per task/));
    expect(t.panel.querySelector(".stage-says")?.getAttribute("aria-busy")).toBeNull();
    t.choose("Rounds", "3");
    await vi.waitFor(() => expect(waiting).toHaveLength(2));
    expect(t.says()).toBe("Estimating…");
    expect(t.panel.querySelector(".stage-says")?.getAttribute("aria-busy")).toBe("true");
    waiting[1]();
    await vi.waitFor(() => expect(t.says()).toMatch(/^About \$0\.30 less per task/));
  });

  it("marks edited stage boxes across stages and resets the whole workflow from card or panel", async () => {
    const t = await open("reviewer", careful(), () => answers(cheaper, { usdPerTask: -0.12 }));
    const reset = t.app.querySelector<HTMLButtonElement>(".workflow-top button.btn-warn.workflow-reset")!;
    const panelReset = () => t.panel.querySelector<HTMLButtonElement>(".stage-acts button.btn-warn.stage-reset")!;
    expect(reset).not.toBeNull();
    expect(reset.textContent).toBe("Reset");
    expect(reset.hidden).toBe(true);
    expect(panelReset()).not.toBeNull();
    expect(panelReset().dataset.act).toBe("reset-workflow");
    expect(panelReset().getAttribute("aria-label")).toBe("Reset changes in careful");
    expect(panelReset().hidden).toBe(true);
    expect(t.box("reviewer").dataset.edited).toBeUndefined();
    expect(t.box("reviewer").querySelector(".stage-edited")).toBeNull();

    t.choose("Model", TIER_LIGHT_OPT);
    await vi.waitFor(() => expect(t.says()).toMatch(/^About \$0\.12 less per task/));
    expect(t.box("reviewer").dataset.edited).toBe("true");
    expect(t.box("reviewer").querySelector("strong .stage-edited")?.textContent).toBe("edited");
    expect(t.box("reviewer").querySelector("strong > .stage-head + .stage-chevron")).not.toBeNull();
    expect(reset.hidden).toBe(false);
    expect(panelReset().hidden).toBe(false);

    t.box("scoper").click();
    t.choose("Splits", "never");
    await vi.waitFor(() => expect(t.sent).toHaveLength(2));
    expect([t.box("reviewer").dataset.edited, t.box("scoper").dataset.edited]).toEqual(["true", "true"]);
    expect(t.box("scoper").querySelector(".stage-edited")?.textContent).toBe("edited");
    expect(panelReset().hidden).toBe(false);

    t.choose("Splits", "into up to 4 parts");
    await vi.waitFor(() => expect(t.box("scoper").dataset.edited).toBeUndefined());
    expect(t.box("scoper").querySelector(".stage-edited")).toBeNull();
    expect(t.box("reviewer").dataset.edited).toBe("true");
    expect(reset.hidden).toBe(false);
    expect(panelReset().hidden).toBe(false);

    // Reset via the card-level warm-amber Reset button clears all edits.
    t.box("reviewer").click();
    reset.click();
    expect(t.box("reviewer").dataset.edited).toBeUndefined();
    expect(t.box("reviewer").querySelector(".stage-edited")).toBeNull();
    expect(reset.hidden).toBe(true);
    expect(panelReset().hidden).toBe(true);
    expect(t.control("Model").selectedOptions[0].text).toBe("gemini-standard");
    expect(t.says()).toBe("Change a setting to see what it does to the cost of a task.");
    expect(t.panel.querySelector("pre")!.hidden).toBe(true);
    expect(t.button("Copy careful")).toBeUndefined();
    expect(t.button("Copy agent prompt")).toBeUndefined();

    // Reset via the stage-panel warm-amber Reset button clears all edits across stages too.
    t.choose("Model", TIER_LIGHT_OPT);
    await vi.waitFor(() => expect(panelReset().hidden).toBe(false));
    t.box("scoper").click();
    t.choose("Splits", "never");
    await vi.waitFor(() => expect(t.box("scoper").dataset.edited).toBe("true"));
    panelReset().click();
    expect([t.box("reviewer").dataset.edited, t.box("scoper").dataset.edited]).toEqual([undefined, undefined]);
    expect(reset.hidden).toBe(true);
    expect(panelReset().hidden).toBe(true);
    expect(t.panel.querySelector<HTMLElement>(".stage-acts")!.hidden).toBe(true);
    expect(t.says()).toBe("Change a setting to see what it does to the cost of a task.");
  });

  it("ignores an in-flight dry-run response that settles after Reset", async () => {
    let finish!: () => void;
    const t = await open("reviewer", careful(), () => new Promise((done) => { finish = () => done(answers(cheaper, { usdPerTask: -0.2 })); }));
    const reset = t.app.querySelector<HTMLButtonElement>(".workflow-top button.btn-warn.workflow-reset")!;
    t.choose("Model", TIER_LIGHT_OPT);
    await vi.waitFor(() => expect(t.says()).toBe("Estimating…"));
    reset.click();
    expect(t.says()).toBe("Change a setting to see what it does to the cost of a task.");
    expect(reset.hidden).toBe(true);
    finish();
    await new Promise((r) => setTimeout(r, 0));
    expect(t.says()).toBe("Change a setting to see what it does to the cost of a task.");
    expect(t.panel.querySelector("pre")!.hidden).toBe(true);
    expect(t.box("reviewer").dataset.edited).toBeUndefined();
  });

  it("slugifies workflow names in control ids and aria-describedby", async () => {
    const w: Workflow = { ...careful(), name: "My Flow / v2" };
    history.replaceState(null, "", `/workflows?workflow=${encodeURIComponent(w.name)}&stage=reviewer`);
    const app = document.createElement("div");
    document.body.replaceChildren(app);
    await mountWorkflows(app, (async (path: RequestInfo | URL) =>
      String(path) === "/api/workflows" ? json({ workflows: [w], choices }) : json({}, 404)) as typeof fetch);
    const model = app.querySelector<HTMLSelectElement>('select[aria-label^="Model, "]')!;
    expect(model.id).toBe("my-flow-v2-setting-0");
    expect(model.getAttribute("aria-describedby")).toBe("my-flow-v2-setting-0-from my-flow-v2-setting-0-why");
    for (const id of model.getAttribute("aria-describedby")!.split(" ")) {
      expect(document.getElementById(id)).not.toBeNull();
    }
  });

  it("surfaces signed-out message and clears stale dry-run results on 401 SignInRequired", async () => {
    let signedOut = false;
    const t = await open("reviewer", careful(), () => signedOut ? new Response("", { status: 401 }) : answers(cheaper, { usdPerTask: -0.12 }));
    t.choose("Model", TIER_LIGHT_OPT);
    await vi.waitFor(() => expect(t.says()).toMatch(/^About \$0\.12 less per task/));
    expect(t.panel.querySelector("pre")!.hidden).toBe(false);

    signedOut = true;
    t.choose("Rounds", "1");
    await vi.waitFor(() => expect(document.querySelector(".signed-out")).not.toBeNull());
    expect(t.says()).toBe("Signed out. Sign in again to try changes.");
    expect(t.panel.querySelector("pre")!.hidden).toBe(true);
    expect(t.button("Copy careful")).toBeUndefined();
    expect(t.panel.querySelector(".fetch-error")).toBeNull();
    expect(t.button("Retry")).toBeUndefined();
    expect(t.panel.querySelector(".stage-result")?.getAttribute("aria-busy")).toBe("false");
  });

  it("says when it could not ask, and asks again", async () => {
    let up = false;
    const t = await open("reviewer", careful(), () => up ? answers(cheaper) : json({ error: "dry_run_unavailable" }, 503));
    t.choose("Model", TIER_LIGHT_OPT);
    await vi.waitFor(() => expect(t.panel.querySelector(".fetch-error p")?.textContent).toBe("The trial cannot run right now."));
    expect(t.button("Copy careful")).toBeUndefined();
    up = true;
    t.button("Retry")!.click();
    await vi.waitFor(() => expect(t.button("Copy careful")).toBeDefined());
    expect([t.panel.querySelector(".fetch-error"), t.sent.length]).toEqual([null, 2]);
  });

  it("gives the entry without an estimate when the factory sends none", async () => {
    const t = await open("reviewer", careful(), () => json({ entry: "workflows:\n", after: cheaper }));
    t.choose("Model", TIER_LIGHT_OPT);
    await vi.waitFor(() => expect(t.says()).toBe("Maku can't estimate this now: GitHub did not say which repositories you can read."));
    expect(t.button("Copy careful")).toBeDefined();
  });

  it("sets what the factory sends as text", async () => {
    const hostile = '<img src="x" onerror="alert(1)">';
    const t = await open("reviewer", careful(), (b) => b.changes.reviewer.maxRounds ? refusal(hostile) : json({ entry: hostile, after: cheaper }));
    t.choose("Model", TIER_LIGHT_OPT);
    await vi.waitFor(() => expect(t.panel.querySelector("pre")!.textContent).toBe(hostile));
    t.choose("Rounds", "1");
    await vi.waitFor(() => expect(t.panel.querySelector(".stage-refusals")!.textContent).toBe(hostile));
    expect(t.panel.querySelector("img")).toBeNull();
  });
});

describe("the estimate's words", () => {
  const rounds = { stage: "reviewer", name: "maxRounds" };
  it.each<[Partial<Estimate>, string]>([
    [{ usdPerTask: -0.12 }, "About $0.12 less per task, if it uses as many tokens as in your last 20 tasks. This says nothing about quality."],
    [{ usdPerTask: 1.5, tasks: 1 }, "About $1.50 more per task, if it uses as many tokens as in your last task. This says nothing about quality."],
    [{ usdPerTask: -0.004 }, "About the same cost per task, if it uses as many tokens as in your last 20 tasks. This says nothing about quality."],
    [{ usdPerTask: -0.12, unknown: [rounds, { stage: "scoper", name: "effort" }] },
      "About $0.12 less per task, if it uses as many tokens as in your last 20 tasks. Maku can't estimate the rest: Reviewer rounds, Planner effort. This says nothing about quality."],
    [{ usdPerTask: 0.5, unknown: [{ stage: "judge", name: "judge" }, { stage: "scoper", name: "model", unpriced: "tier-light" }] },
      "About $0.50 more per task, if it uses as many tokens as in your last 20 tasks. Maku can't estimate the rest: Judge, Planner model (no price for tier-light). This says nothing about quality."],
    [{ unknown: [rounds] }, "Maku can't estimate this."],
    [{ unknown: [rounds, { stage: "reviewer", name: "model", unpriced: "tier-light" }] }, "Maku can't estimate this: it has no price for tier-light."],
    [{ tasks: 0, unknown: [{ stage: "reviewer", name: "model" }] }, "Maku can't estimate this yet: no finished task shows how many tokens this stage uses."],
    [{}, "The same cost per task: this changes nothing in what runs."],
  ])("%j", (e, want) => expect(estimateWords({ tasks: 20, ...e }).join("")).toBe(want));
});

describe("the open stage", () => {
  it("leaves the focus where it is, and gives it back to its stage on Escape", async () => {
    const t = await open("scoper");
    const reviewer = t.box("reviewer");
    reviewer.focus();
    reviewer.click();
    expect(document.activeElement).toBe(reviewer);
    const model = t.control("Model"), escape = () => model.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    model.focus();
    const matches = vi.spyOn(model, "matches").mockImplementation((q) => q === "select:open"); // its list of options is open
    escape();
    expect(t.panel.hidden).toBe(false);
    matches.mockRestore();
    escape();
    expect([t.panel.hidden, reviewer.getAttribute("aria-expanded"), document.activeElement === reviewer, location.search]).toEqual([true, "false", true, ""]);
  });

  it("is under its own stage where the stages are in one column, and at the foot of the card elsewhere", async () => {
    let narrow = true;
    const turned: (() => void)[] = [];
    vi.stubGlobal("matchMedia", (q: string) => ({ get matches() { return narrow && q === "(max-width: 640px)"; }, addEventListener: (_: string, f: () => void) => turned.push(f) }));
    const t = await open("scoper");
    expect(t.panel.previousElementSibling).toBe(t.box("scoper"));
    t.box("judge").click();
    expect(t.panel.previousElementSibling).toBe(t.box("judge"));
    narrow = false;
    turned.forEach((f) => f());
    expect(t.app.querySelector(".workflow")!.lastElementChild).toBe(t.panel);
    expect(t.panel.querySelector("h3")!.textContent).toBe("Judge in careful");
  });
});
