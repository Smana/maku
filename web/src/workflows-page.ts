// SPDX-License-Identifier: Apache-2.0

// The Workflows page: what each workflow runs, stage by stage, which settings the platform wrote itself, how it has
// done, and where a failed task goes next. It changes nothing: workflows live in the platform's config. The names and
// the descriptions come from there, so they are set as text, never as markup.

import { statePill } from "./badges";
import { button, el } from "./controls";
import { plural, usd } from "./format";
import { icon } from "./icons";
import { INTROS } from "./intros";
import { readQuery, syncQuery } from "./query";
import { repositoryHref } from "./repository-page";
import { failed, settingsFrame, type CatalogueProfile } from "./settings";
import { read } from "./settings-api";
import { editedStages, mark, marked, resetTrial, slug, stagePanel, type Tries } from "./stage-panel";
import { modelWords, type Choices } from "./stage-settings";
import { emptyState, loadingSkeleton } from "./states";
import type { ThemeController } from "./theme";
import { workflowResults, type Results } from "./workflow-results";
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
  results?: Results;
  from: Record<string, string>;
}

// The same stage is always in the same column. A role of the platform's own only reads, as the judge does, and shares
// its column. A triager is alone in its workflow: it looks into a task and changes nothing.
const COLUMNS = new Map([["scoper", 1], ["tester", 2], ["implementer", 3], ["triager", 3], ["judge", 4], ["reviewer", 5]]);
const columnOf = (s: Stage): number => COLUMNS.get(s.role) ?? 4;

const line = (text: string) => el("span", { textContent: text });

// does is what a stage does, in a few words; "" for one that only does its work.
function does(s: Stage, before: Stage[]): string {
  const own = !COLUMNS.has(s.role);
  return [
    s.when ? "only where a repository asks" : "",
    s.role === "judge" ? "checks the evidence" : "",
    own ? "your own role, read-only" : "",
    own && before.some((b) => b.role === "reviewer") ? "after the reviewer" : "",
    s.checks ? "runs your checks" : "",
    ...stageDoes(s.role === "judge" ? { ...s, judge: undefined } : s),
  ].filter(Boolean).join(", ");
}

// stageItem is one stage of w: a button that opens its settings in panel.
function stageItem(w: Workflow, s: Stage, before: Stage[], panel: HTMLElement, tries?: Tries): HTMLLIElement {
  const li = el("li", { className: "stage" });
  li.style.setProperty("--column", String(columnOf(s)));
  if (s.when) li.dataset.asked = "";
  if (before.some((b) => columnOf(b) === columnOf(s))) li.dataset.below = ""; // under the one that has its column
  const box = el("button", { className: "stage-box", type: "button" });
  box.dataset.stage = s.role;
  box.setAttribute("aria-expanded", "false");
  box.setAttribute("aria-controls", panel.id);
  box.onclick = () => toggle(w, s, box, panel, tries);
  const label = stageName(s.role);
  const name = el("strong");
  name.append(...marked(w.from.stages !== "yours" && Object.values(s.from).includes("yours"), label,
    el("span", { className: "sr-only", textContent: ` in ${w.name}` })));
  const model = modelWords(s);
  const spec = [
    model.toLowerCase() === label.toLowerCase() ? "" : model,
    s.from.effort === "agent" || !s.effort ? "" : `${s.effort} effort`,
  ].filter(Boolean).join(", ");
  const chevron = icon("chevron");
  chevron.classList.add("stage-chevron");
  name.append(chevron);
  box.append(name, line(spec), line(does(s, before)));
  li.append(box);
  return li;
}

// syncEdited updates each stage box's dirty indicator and the workflow-level Reset button.
function syncEdited(card: HTMLElement, edited: Set<string>, reset?: HTMLButtonElement): void {
  for (const box of card.querySelectorAll<HTMLElement>(".stage-box")) {
    const dirty = edited.has(box.dataset.stage ?? "");
    if (dirty) {
      box.dataset.edited = "true";
      if (!box.querySelector(".stage-edited")) {
        const badge = el("span", { className: "stage-edited", textContent: "edited" });
        const chevron = box.querySelector(".stage-chevron");
        if (chevron) chevron.before(badge); else box.querySelector("strong")?.append(badge);
      }
    } else {
      delete box.dataset.edited;
      box.querySelector(".stage-edited")?.remove();
    }
  }
  if (reset) {
    if (edited.size === 0 && document.activeElement === reset) {
      (opened(card) ?? card.querySelector<HTMLElement>(".stage-box"))?.focus({ preventScroll: true });
    }
    reset.hidden = edited.size === 0;
  }
}

const opened = (card: HTMLElement) => card.querySelector<HTMLElement>('.stage-box[aria-expanded="true"]');

// inColumn is the width at which the stages are in one column (app.css). place then puts the open stage of a card under
// its own box, and else at the foot of the card.
const inColumn = () => typeof matchMedia === "function" ? matchMedia("(max-width: 900px)") : undefined;
function place(card: HTMLElement): void {
  const panel = card.querySelector(".stage-panel")!, box = opened(card);
  if (box && inColumn()?.matches) box.after(panel); else card.append(panel);
}

// choosing is whether a select has its list open: Escape is then for that list. Firefox tells the page of it too.
const choosing = (e: Element): boolean => { try { return e.matches("select:open"); } catch { return false; } };

// toggle opens stage s of w under its row, in place of the one open there, or closes it. The address names the last one
// opened, and its workflow is the marked one.
function toggle(w: Workflow, s: Stage, box: HTMLElement, panel: HTMLElement, tries?: Tries): void {
  const on = box.getAttribute("aria-expanded") !== "true";
  const card = panel.closest<HTMLElement>(".workflow")!;
  for (const b of card.querySelectorAll(".stage-box")) b.setAttribute("aria-expanded", String(on && b === box));
  panel.replaceChildren(...(on ? stagePanel(w, s.role, tries) : []));
  panel.hidden = !on;
  place(card);
  for (const c of card.parentElement!.querySelectorAll(".workflow")) c.toggleAttribute("data-linked", on && c === card);
  syncQuery({ workflow: on ? w.name : "", stage: on ? s.role : "" });
  if (on) panel.scrollIntoView?.({ block: "nearest" });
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

// workflowCard is one workflow's row: its name and what it may spend, its stages, how it has done, where a failed task
// goes when that is not the workflow below, and under them the stage that is open.
function workflowCard(w: Workflow, elsewhere: boolean, tries?: Tries, register?: (name: string, sync: (edited: Set<string>) => void) => void): HTMLElement {
  const card = el("section", { className: "workflow" });
  card.dataset.workflow = w.name;
  const top = el("div", { className: "workflow-top" });
  const what = el("span", { className: "workflow-what" }), cost = el("span", { className: "workflow-cost" });
  if (w.description) what.append(...marked(wrote(w, "description"), w.description));
  cost.append(...marked(wrote(w, "budget"), "up to ", el("strong", { textContent: usd(w.ceilingUSD * 1e6) })));
  top.append(...marked(w.from.stages === "yours", el("h2", { textContent: w.name })), cost, ...defaultIn(w.defaultIn ?? []), what);
  let reset: HTMLButtonElement | undefined;
  if (tries) {
    reset = button("Reset", "reset-workflow", () => resetTrial(w.name, tries));
    reset.className = "btn-quiet workflow-reset";
    reset.setAttribute("aria-label", `Reset changes in ${w.name}`);
    reset.hidden = true;
    top.append(reset);
  }
  card.append(top);
  const stages = w.stages ?? [];
  const panel = el("div", { className: "stage-panel", id: `stage-of-${slug(w.name)}`, hidden: true });
  if (stages.length) {
    const ol = el("ol", { className: "workflow-line" });
    const columns = stages.map(columnOf); // the line that joins the boxes goes from the first column to the last
    ol.style.setProperty("--first", String(Math.min(...columns)));
    ol.style.setProperty("--last", String(Math.max(...columns) + 1));
    ol.append(...stages.map((s, i) => stageItem(w, s, stages.slice(0, i), panel, tries)));
    card.append(ol);
  } else card.append(el("p", { className: "workflow-triage", textContent: "Triage chooses its stages for each task." }));
  card.append(...workflowResults(w.results));
  const next = nextWorkflow(w);
  if (next && elsewhere) {
    const p = el("p", { className: "workflow-elsewhere" });
    p.append(...marked(wrote(w, ...NEXT), next));
    card.append(p);
  }
  card.append(panel);
  if (tries) {
    const sync = (edited: Set<string>) => syncEdited(card, edited, reset);
    register?.(w.name, sync);
    sync(editedStages(w.name, tries));
  }
  card.onkeydown = (e) => {
    const box = opened(card), on = e.target as Element;
    if (e.key !== "Escape" || !box || !(box.contains(on) || panel.contains(on)) || choosing(on)) return;
    box.click(); // closes it
    box.focus();
  };
  return card;
}

// page is every workflow in one column, with an arrow down to the next one where a failed task goes there.
function page(workflows: Workflow[], tries?: Tries): Node[] {
  if (!workflows.length) return [emptyState({ title: "No workflows to show.", body: "No configured workflows are visible for your repositories." })];
  const syncs = new Map<string, (edited: Set<string>) => void>();
  if (tries) {
    const prev = tries.onChange;
    tries.onChange = (workflow, edited) => {
      syncs.get(workflow)?.(edited);
      prev?.(workflow, edited);
    };
  }
  const out: HTMLElement[] = [];
  for (const [i, w] of workflows.entries()) {
    const why = arrow(w, workflows[i + 1]?.name);
    out.push(workflowCard(w, !why, tries, (name, sync) => syncs.set(name, sync)));
    if (!why) continue;
    const p = el("p", { className: "workflow-next" });
    const short = el("span");
    short.setAttribute("aria-hidden", "true"); // the whole sentence follows for a screen reader
    short.append(icon("down"), ...marked(wrote(w, ...NEXT), why));
    p.append(short, el("span", { className: "sr-only", textContent: nextWorkflow(w) }));
    out.push(p);
  }
  const legend = el("p", { className: "workflow-legend" });
  if (out.some((e) => e.querySelector(".yours"))) legend.append(mark(), " marks a setting from your platform's config. The rest comes with Maku.");
  if (workflows.some((w) => w.results)) legend.append(legend.hasChildNodes() ? " " : "", "Results cover the repositories you can read.");
  return legend.hasChildNodes() ? [legend, ...out] : out;
}

// mountWorkflows renders the page. Its address may name a workflow, and a stage to open:
// /workflows?workflow=careful&stage=reviewer.
export async function mountWorkflows(app: HTMLElement, get: typeof fetch = fetch, theme?: ThemeController): Promise<void> {
  const main = settingsFrame(app, "Workflows", "/system", theme, get,
    { crumbs: [{ label: "System", href: "/system" }, { label: "Workflows" }], intro: INTROS.workflows });
  main.append(loadingSkeleton("Loading the workflows"));
  try {
    const { workflows, choices } = await read<{ workflows: Workflow[]; choices?: Choices }>("/api/workflows", get);
    main.replaceChildren(...page(workflows, choices && { choices, get, trials: new Map() }));
  } catch (e) {
    return failed(main, e, () => void mountWorkflows(app, get, theme));
  }
  inColumn()?.addEventListener("change", () => main.querySelectorAll<HTMLElement>(".workflow").forEach(place));
  const linked = [...main.querySelectorAll<HTMLElement>(".workflow")].find((c) => c.dataset.workflow === readQuery("workflow"));
  if (!linked) return;
  linked.dataset.linked = "";
  linked.scrollIntoView?.({ block: "start" });
  const box = [...linked.querySelectorAll<HTMLElement>(".stage-box")].find((b) => b.dataset.stage === readQuery("stage"));
  box?.click();
  box?.focus({ preventScroll: true });
}
