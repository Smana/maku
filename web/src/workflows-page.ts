// SPDX-License-Identifier: Apache-2.0

// The Workflows page: what each workflow runs, stage by stage, which settings the platform wrote itself, and where a
// failed task goes next. It changes nothing: workflows live in the platform's config. The names and the descriptions
// come from there, so they are set as text, never as markup.

import { statePill } from "./badges";
import { el } from "./controls";
import { plural, usd } from "./format";
import { icon } from "./icons";
import { INTROS } from "./intros";
import { readQuery } from "./query";
import { repositoryHref } from "./repository-page";
import { failed, settingsFrame, type CatalogueProfile } from "./settings";
import { read } from "./settings-api";
import { loadingSkeleton } from "./states";
import type { ThemeController } from "./theme";
import { nextWorkflow, stageDoes, stageName, type WorkflowStage } from "./workflow-words";

// Stage and Workflow are GET /api/workflows's shapes (Go's offer.WorkflowStage and offer.Workflow). from is where each
// setting comes from, by its name in the config: "yours", "shipped", or, where nothing is written, "budget" for a model
// that follows the workflow's budget and "agent" for the coding agent's own effort.
export interface Stage extends WorkflowStage {
  tier?: string; privateModel?: string; checks?: boolean; stallSteps?: number;
  from: Record<string, string>;
}
export interface Workflow extends Pick<CatalogueProfile, "stepUp" | "stepUpCeilingUSD" | "escalation"> {
  name: string; description?: string; ceilingUSD: number;
  stages?: Stage[]; // in the order they run, the judge as one of its own; none where triage chooses them
  defaultIn?: string[]; // only the repositories the viewer reads
  from: Record<string, string>;
}

// The same stage is always in the same column. A role of the platform's own only reads, as the judge does, and shares
// its column. A triager is alone in its workflow: it looks into a task and changes nothing.
const COLUMNS = new Map([["scoper", 1], ["tester", 2], ["implementer", 3], ["triager", 3], ["judge", 4], ["reviewer", 5]]);
const columnOf = (s: Stage): number => COLUMNS.get(s.role) ?? 4;

const line = (text: string) => el("span", { textContent: text });

// marked is parts, and the mark of what the platform wrote when yours.
function marked(yours: boolean, ...parts: (string | Node)[]): (string | Node)[] {
  return yours ? [...parts, " ", el("span", { className: "yours", textContent: "yours" })] : parts;
}

// modelWords is what a stage's runs run on: the size its workflow's budget gives, or the model a config names.
function modelWords(s: Stage): string {
  const size = s.from.model === "budget" ? s.tier : s.model?.match(/^tier-(.+)$/)?.[1];
  return size ? `${size} model` : s.model ?? "";
}

// does is what a stage does, in a few words; "" for one that only does its work.
function does(s: Stage, before: Stage[]): string {
  const own = !COLUMNS.has(s.role);
  return [
    s.when ? "only where a repository asks" : "",
    s.role === "judge" ? "checks the evidence" : "",
    own ? "your own role, read-only" : "",
    own && before.some((b) => b.role === "reviewer") ? "after the reviewer" : "",
    s.checks ? "runs your checks" : "",
    ...stageDoes(s),
  ].filter(Boolean).join(", ");
}

function stageItem(s: Stage, before: Stage[], own: boolean): HTMLLIElement {
  const li = el("li", { className: "stage" });
  li.style.setProperty("--column", String(columnOf(s)));
  if (s.when) li.dataset.asked = "";
  if (before.some((b) => columnOf(b) === columnOf(s))) li.dataset.below = ""; // under the one that has its column
  const box = el("div", { className: "stage-box" });
  const name = el("strong");
  name.append(...marked(!own && Object.values(s.from).includes("yours"), stageName(s.role)));
  box.append(name, line([modelWords(s), s.from.effort === "agent" ? "" : s.effort].filter(Boolean).join(", ")), line(does(s, before)));
  li.append(box);
  return li;
}

// defaultIn names where a workflow runs when nothing names another: the one repository, or how many and their list.
function defaultIn(repositories: string[]): Node[] {
  const link = (repository: string, label: string | Node) => {
    const a = el("a", { href: repositoryHref(repository) });
    a.append(label);
    return a;
  };
  if (!repositories.length) return [];
  if (repositories.length === 1) {
    const a = link(repositories[0], statePill(`default in ${repositories[0]}`, "info"));
    a.className = "workflow-default";
    return [a];
  }
  const d = el("details", { className: "workflow-default" });
  const s = el("summary"), ul = el("ul");
  s.append(statePill(`default in ${plural(repositories.length, "repository", "repositories")}`, "info"));
  for (const repository of repositories) {
    const li = el("li");
    li.append(link(repository, repository));
    ul.append(li);
  }
  d.append(s, ul);
  return [d];
}

// wrote is whether the platform's config has one of these settings of w. A workflow that is all the platform's says so
// once, beside its name.
const wrote = (w: Workflow, ...keys: string[]): boolean => w.from.stages !== "yours" && keys.some((k) => w.from[k] === "yours");
const NEXT = ["stepUp", "escalation.outOfBudget", "escalation.notConverged"];

// arrow is why a failed task moves to the workflow below, in an arrow's few words; "" when it goes elsewhere.
function arrow(w: Workflow, below: string | undefined): string {
  if (!below) return "";
  if (w.stepUp === below) return "if it fails";
  return w.escalation?.outOfBudget === below && w.escalation.notConverged === below ? "if it runs out of budget or rounds" : "";
}

// workflowCard is one workflow's row: its name and what it may spend, its stages, and under them where a failed task
// goes when that is not the workflow below.
function workflowCard(w: Workflow, elsewhere: boolean): HTMLElement {
  const own = w.from.stages === "yours";
  const card = el("section", { className: "workflow" });
  card.dataset.workflow = w.name;
  const top = el("div", { className: "workflow-top" });
  const what = el("span", { className: "workflow-what" }), cost = el("span", { className: "workflow-cost" });
  if (w.description) what.append(...marked(wrote(w, "description"), w.description));
  cost.append(...marked(wrote(w, "budget"), "up to ", el("strong", { textContent: usd(w.ceilingUSD * 1e6) })));
  top.append(...marked(own, el("h2", { textContent: w.name })), cost, ...defaultIn(w.defaultIn ?? []), what);
  card.append(top);
  const stages = w.stages ?? [];
  if (stages.length) {
    const ol = el("ol", { className: "workflow-line" });
    const columns = stages.map(columnOf); // the line that joins the boxes goes from the first column to the last
    ol.style.setProperty("--first", String(Math.min(...columns)));
    ol.style.setProperty("--last", String(Math.max(...columns) + 1));
    ol.append(...stages.map((s, i) => stageItem(s, stages.slice(0, i), own)));
    card.append(ol);
  } else card.append(el("p", { className: "workflow-triage", textContent: "Triage chooses its stages for each task." }));
  const next = nextWorkflow(w);
  if (next && elsewhere) {
    const p = el("p", { className: "workflow-elsewhere" });
    p.append(...marked(wrote(w, ...NEXT), next));
    card.append(p);
  }
  return card;
}

// page is every workflow in one column, with an arrow down to the next one where a failed task goes there.
function page(workflows: Workflow[]): Node[] {
  const out: HTMLElement[] = [];
  for (const [i, w] of workflows.entries()) {
    const why = arrow(w, workflows[i + 1]?.name);
    out.push(workflowCard(w, !why));
    if (!why) continue;
    const p = el("p", { className: "workflow-next" });
    const short = el("span");
    short.setAttribute("aria-hidden", "true"); // the whole sentence follows for a screen reader
    short.append(icon("down"), ...marked(wrote(w, ...NEXT), why));
    p.append(short, el("span", { className: "sr-only", textContent: nextWorkflow(w) }));
    out.push(p);
  }
  if (!out.some((e) => e.querySelector(".yours"))) return out;
  const legend = el("p", { className: "workflow-legend" });
  legend.append(...marked(true).slice(1), " marks a setting from your platform's config. The rest comes with Maku.");
  return [legend, ...out];
}

// mountWorkflows renders the page. Its address may name a workflow: /workflows?workflow=careful.
export async function mountWorkflows(app: HTMLElement, get: typeof fetch = fetch, theme?: ThemeController): Promise<void> {
  const main = settingsFrame(app, "Workflows", "/system", theme, get,
    { crumbs: [{ label: "System", href: "/system" }, { label: "Workflows" }], intro: INTROS.workflows });
  main.append(loadingSkeleton("Loading the workflows"));
  try {
    main.replaceChildren(...page((await read<{ workflows: Workflow[] }>("/api/workflows", get)).workflows));
  } catch (e) {
    return failed(main, e, () => void mountWorkflows(app, get, theme));
  }
  const linked = [...main.querySelectorAll<HTMLElement>(".workflow")].find((c) => c.dataset.workflow === readQuery("workflow"));
  if (!linked) return;
  linked.dataset.linked = "";
  linked.scrollIntoView?.({ block: "start" });
}
