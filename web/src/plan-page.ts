// SPDX-License-Identifier: Apache-2.0

// One page to approve a plan (/plans/{id}): its project's page before the project runs. The steps, their order, the
// amounts and the words are the broker's: the page adds nothing up. Start files the issues, links them and has them
// started, in as many requests as that takes, and ends on the project's page. Titles and texts are somebody's words,
// set as text, never as markup.

import { api, nav, SignInRequired } from "./api";
import { busy } from "./busy";
import { button, el, labelled, named } from "./controls";
import { usd } from "./format";
import { icon } from "./icons";
import { INTROS } from "./intros";
import { keepPlace } from "./keep";
import { outLink } from "./links";
import { choiceLabel, forgetTaskPlan, readRefusal, startRefusalCopy } from "./newtask";
import { dotted, markOf, releaseItem, repoIn, type ProjectRelease } from "./projects";
import { REFUSALS } from "./refusals";
import { mountShell, tabTitle } from "./shell";
import { emptyState, loadingSkeleton, renderFetchError } from "./states";
import type { ThemeController } from "./theme";

// An issue of the plan: index is its place there, which names it until it is filed, and microUSD the most it may
// cost on its workflow. outcome is there when it does not ask for a change. waits says what has to happen first.
export interface PlanIssue {
  index: number; repository: string; title: string; workflow: string; microUSD: number;
  outcome?: string; waits?: string; filed?: { issue: number; url: string };
}

export interface PlanStep { number: number; releases?: ProjectRelease[]; issues: PlanIssue[] }

// A repository the plan files in. Where the viewer may not start tasks, its issues are filed and wait. workflows are
// those the viewer may give an issue there, the repository's default first; without them it is a maintainer's choice.
export interface PlanRepository {
  repository: string; canStart: boolean; canStartWhy?: string; starters?: string[];
  workflows?: { name: string; description?: string; microUSD: number }[];
  outcomes?: string[];
}

// What the page is drawn from. project has an id when it exists already, and a body when the plan makes it. does says
// what Start does, a sentence each, and label is the button's words: without them there is nothing to press.
export interface PlanApproval {
  project: { id?: string; title: string; body?: string; repository: string; issue?: number; url?: string };
  steps: PlanStep[]; repositories: PlanRepository[]; issues: number; microUSD: number;
  does?: string[]; label?: string; started?: boolean;
}

// POST /api/handoffs/{id}/check?projects=1 (docs/reference/api.md). issues have the texts, and filed says which of the
// filed ones a Start is still to start. A plan that files into no project has no approval.
export interface PlanCheck {
  id: string; hash: string; canStart?: boolean; canStartWhy?: string;
  issues?: { index: number; body: string }[]; filed?: { index: number; toStart?: boolean }[]; approval?: PlanApproval;
}

interface PlanStarted {
  more?: boolean; text?: string; project?: { id?: string; issue?: number; url?: string };
  issues?: { index: number; issue: number; url: string }[];
}

type Change = { issue: number; workflow?: string; outcome?: string };

// planRoute reads a plan's page out of a path: its id, or "" for any other path.
export const planRoute = (pathname: string): string => pathname.match(/^\/plans\/([^/]+)$/)?.[1] ?? "";

// A plan in a project is read and changed in one place. projects=1 says that this page can show it.
const CHECK = "check?projects=1";

// issueItem is one issue: a line that opens on what it waits for, what may still change, and its text.
function issueItem(is: PlanIssue, v: PlanCheck, a: PlanApproval, fixed: boolean, change: (c: Change) => void): HTMLLIElement {
  const repo = a.repositories.find((r) => r.repository === is.repository);
  const name = repoIn(a.project.repository, is.repository) + (is.filed ? `#${is.filed.issue}` : "");
  // A Start leaves the issues of a repository that is not the viewer's to start, and one that somebody filed by hand.
  const left = !!a.label && (repo?.canStart === false || (!!is.filed && !v.filed?.some((f) => f.index === is.index && f.toStart)));
  const costText = dotted(is.workflow, is.outcome?.replace("-", " ") ?? "", left ? "not in this Start" : usd(is.microUSD));
  const line = el("summary");
  line.append(el("span", { className: "project-ref", textContent: name }), el("span", { className: "project-title", textContent: is.title }),
    el("span", { className: "plan-cost", textContent: costText }));
  const open = el("div", { className: "plan-open" });
  if (is.waits) {
    const waits = el("p", { className: "plan-waits" });
    waits.append(icon("hourglass"), el("span", { textContent: is.waits }));
    open.append(waits);
  }
  if (is.filed) open.append(onGitHub(name, is.filed.url));
  const opts = fixed ? null : issueOptions(is, repo, change);
  if (opts) open.append(opts);
  line.setAttribute("aria-label", opts
    ? `${name} ${is.title}, ${costText}. Open to read the issue and change options.`
    : `${name} ${is.title}, ${costText}. Open to read the issue.`);
  open.append(el("pre", { className: "new-task-body", textContent: v.issues?.find((i) => i.index === is.index)?.body ?? "" }));
  const fold = el("details");
  fold.append(line, open);
  const li = el("li", { className: "plan-issue" });
  li.dataset.keep = `issue ${is.index}`;
  li.append(fold);
  return li;
}

function onGitHub(name: string, url: string): HTMLElement {
  const p = el("p");
  p.append(outLink(`Open ${name} on GitHub`, url));
  return p;
}

// issueOptions are the two choices an issue has before anything of its plan is filed. Both are hidden on repositories
// the viewer may not start tasks in, and Plan first is hidden where the repository's outcomes exclude it.
function issueOptions(is: PlanIssue, repo: PlanRepository | undefined, change: (c: Change) => void): HTMLElement | null {
  if (!repo?.canStart) return null;
  const options = el("div", { className: "new-task-options" });
  const workflows = repo.workflows ?? [];
  if (workflows.length > 1) {
    const pick = named(el("select", { name: "workflow" }), `Workflow: ${is.title}`);
    pick.append(...workflows.map((w, i) => el("option", { value: w.name, selected: w.name === is.workflow,
      textContent: choiceLabel({ name: w.name, description: w.description, ceilingUSD: w.microUSD / 1e6 }, i === 0, 1) })));
    pick.onchange = () => change({ issue: is.index, workflow: pick.selectedIndex === 0 ? "" : pick.value });
    options.append(labelled("Workflow", pick));
  }
  const allowsPlanFirst = !repo.outcomes || repo.outcomes.includes("plan-first");
  if (allowsPlanFirst && (!is.outcome || is.outcome === "plan-first")) {
    const first = named(el("input", { type: "checkbox", name: "planFirst", checked: !!is.outcome }), `Plan first: ${is.title}`);
    first.onchange = () => change({ issue: is.index, outcome: first.checked ? "plan-first" : "change" });
    const label = el("label", { className: "new-task-check" });
    label.append(first, " Plan first");
    options.append(label);
  }
  return options.childElementCount > 0 ? options : null;
}

// projectPart is the project that the issues go into: the one they are added to, or the umbrella issue that makes it.
function projectPart(p: PlanApproval["project"]): HTMLElement {
  if (p.id) {
    const line = el("p", { className: "project-summary" });
    line.append(el("a", { href: `/projects/${encodeURIComponent(p.id)}`, textContent: "Open the project" }), outLink(`${p.repository}#${p.issue}`, p.url ?? ""));
    return line;
  }
  const umbrella = el("details", { className: "plan-umbrella" });
  umbrella.append(el("summary", { textContent: `The umbrella issue, in ${p.repository}` }));
  if (p.issue) umbrella.append(onGitHub(`${repoIn(p.repository, p.repository)}#${p.issue}`, p.url ?? ""));
  umbrella.append(el("pre", { className: "new-task-body", textContent: p.body ?? "" }));
  return umbrella;
}

// planBody is the page over its Start: the project, then the steps as the project's page shows them.
function planBody(v: PlanCheck, a: PlanApproval, pressed: boolean, change: (c: Change) => void): Node[] {
  const home = a.project.repository;
  const issues = a.steps.flatMap((s) => s.issues);
  // Once one of them is on GitHub, or on its way there, the plan does not change any more.
  const fixed = pressed || issues.some((is) => is.filed) || (!a.project.id && !!a.project.issue);
  const steps = el("ol", { className: "rooms project-steps" });
  steps.append(...a.steps.flatMap((s) => {
    const li = el("li", { className: "project-step" });
    const list = el("ul", { className: "plan-issues" });
    list.append(...s.issues.map((is) => issueItem(is, v, a, fixed, change)));
    li.append(markOf(String(s.number)), el("h2", { className: "project-step-name", textContent: `Step ${s.number}` }), list);
    return [...(s.releases ?? []).map((r) => releaseItem(r, s.number, home)), li];
  }));
  // One width for the repositories' names, the longest one's, so that the titles line up from step to step.
  const names = issues.map((is) => repoIn(home, is.repository).length + (is.filed ? `#${is.filed.issue}`.length : 0));
  steps.style.setProperty("--plan-ref", `${Math.min(Math.max(0, ...names), 24)}ch`);
  const hasWorkflow = !fixed && !!steps.querySelector('select[name="workflow"]');
  const hasPlanFirst = !fixed && !!steps.querySelector('input[name="planFirst"]');
  const hintText = hasWorkflow && hasPlanFirst ? "Open an issue to read its text, choose its workflow, or set Plan first."
    : hasWorkflow ? "Open an issue to read its text or choose its workflow."
    : hasPlanFirst ? "Open an issue to read its text or set Plan first." : "";
  const hint = hintText ? [el("p", { className: "project-note", textContent: hintText })] : [];
  return [projectPart(a.project), ...hint, steps];
}

// mountPlan renders /plans/{id}. Each change is sent at once, and the broker's answer is the whole plan again. What
// Start has filed stays filed whatever stops it, so that the next press, or the next visit, goes on from there.
export async function mountPlan(app: HTMLElement, id: string, get: typeof fetch = fetch, theme?: ThemeController): Promise<void> {
  const shell = mountShell(app, { section: "projects", title: "Plan", crumbs: [{ label: "Projects", href: "/projects" }, { label: "Plan" }], intro: INTROS.plan, get, theme });
  shell.main.append(loadingSkeleton("Loading the plan…"));

  // send asks the broker about the plan: is holds its answer, and without one error and message say why, in its words
  // when it has some. Neither is there once the session ended: the page's own line says that.
  const send = async <T>(act: string, body: object, otherwise: (why: string) => string): Promise<{ is?: T; error?: string; message?: string }> => {
    try {
      const r = await api(`/api/handoffs/${encodeURIComponent(id)}/${act}`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) }, get);
      if (r.ok) return { is: (await r.json()) as T };
      const { error = "failed", message = "" } = await readRefusal(r);
      // One that begins with its code is written for a coding agent.
      const own = message.startsWith(`${error}: `) ? REFUSALS[error] ?? message.slice(error.length + 2) : message;
      return { error, message: own || otherwise(`HTTP ${r.status}`) };
    } catch (e) {
      return e instanceof SignInRequired ? {} : { error: "lost", message: otherwise(e instanceof Error ? e.message : String(e)) };
    }
  };
  // instead is the page when there is no plan to show: it is gone, or the viewer's account is not linked.
  let gone = false;
  const alive = () => !gone && shell.main.isConnected && app.isConnected;
  const instead = (error?: string): boolean => {
    const page = error === "handoff_expired" ? emptyState({ title: "No such plan", action: el("a", { href: "/projects", textContent: "All projects" }),
      body: "A plan is for the person who asked for it, and is kept for 24 hours. Ask your coding agent to hand it off again." })
      : error === "not_linked" ? emptyState({ title: "Link your GitHub account", action: el("a", { href: "/link/github", textContent: "Link your GitHub account" }),
        body: "Maku reads there what you may start. Then open this page again." }) : undefined;
    if (page) {
      gone = true;
      shell.main.replaceChildren(page);
    }
    return !!page;
  };
  // leave goes to the project in place of the plan, which Back would only send there again.
  const leave = (project?: string) => {
    if (!alive()) return;
    forgetTaskPlan(id);
    nav.replace(project ? `/projects/${encodeURIComponent(project)}` : "/projects");
  };

  const first = await send<PlanCheck>(CHECK, {}, (why) => `This plan is unavailable: ${why}.`);
  if (!alive()) return;
  if (instead(first.error)) return;
  if (!first.is) return shell.main.replaceChildren(renderFetchError(first.message ?? "Signed out.", () => void mountPlan(app, id, get, theme)));
  let v = first.is;
  if (!v.approval) {
    return shell.main.replaceChildren(emptyState({ title: "This plan makes no project", action: el("a", { href: "/?new=1", textContent: "New task" }),
      body: "Start it where it was made: in New task, or from your coding agent." }));
  }
  if (v.approval.started) return leave(v.approval.project.id);

  const body = el("div", { className: "project plan" });
  const does = el("div", { className: "plan-does", id: "plan-does" });
  const said = el("p", { className: "plan-said" }), live = el("p", { className: "sr-only" });
  for (const line of [said, live]) line.setAttribute("role", "status");
  const startBtn = button("", "start-plan", () => void busy(startBtn, "Starting\u2026", start).then(paint));
  startBtn.className = "primary";
  startBtn.setAttribute("aria-describedby", does.id);
  const press = el("div", { className: "plan-press" }); // what a phone keeps in sight while the plan is read
  press.append(said);
  const foot = named(el("section", { className: "plan-start" }), "Start");
  foot.append(does, press, live);
  shell.main.replaceChildren(body, foot);

  // word is what the last press or change came to. whole: a press, which says what is done and what comes next, in place
  // of the broker's first sentence.
  let word: { text?: string; bad?: boolean; whole?: boolean } = {};
  let pressed = false, changing = 0;
  const paint = () => {
    if (!alive()) return;
    const a = v.approval!;
    if (a.started) return leave(a.project.id);
    const title = a.project.id ? `Add to ${a.project.title}` : a.project.title;
    document.title = tabTitle(title);
    shell.header.querySelector("h1")!.textContent = title;
    keepPlace(body, () => body.replaceChildren(...planBody(v, a, pressed, change)));
    said.textContent = word.text ?? "";
    said.dataset.tone = word.bad ? "bad" : "";
    const lines = (a.does ?? []).slice(word.whole ? 1 : 0);
    if (!v.canStart && v.canStartWhy !== "not_maintainer") lines.push(startRefusalCopy(v.canStartWhy)); // that one they say
    does.replaceChildren(...lines.map((textContent) => el("p", { textContent })));
    if (!a.label) startBtn.remove();
    else if (!startBtn.isConnected) press.append(startBtn);
    press.hidden = !a.label && !word.text;
    if (pressed) return; // the button says so
    startBtn.textContent = a.label ?? "";
    startBtn.disabled = changing > 0;
  };

  const reread = async () => { v = (await send<PlanCheck>(CHECK, {}, String)).is ?? v; };

  // Changes go one after the other: each makes a new plan of the one before. Nothing starts until the last is in.
  let last = Promise.resolve();
  const change = (c: Change) => {
    if (!alive()) return;
    changing++;
    startBtn.disabled = true;
    word = {};
    last = last.then(async () => {
      if (!alive()) return;
      const sent = await send<PlanCheck>(CHECK, c, (why) => `The plan is not changed: ${why}. Try again.`);
      if (!alive() || instead(sent.error)) return;
      v = sent.is ?? v;
      if (sent.message) word = { text: sent.message, bad: true };
      if (sent.error === "plan_filed") await reread();
      if (!alive()) return;
      if (--changing > 0) return;
      paint();
      live.textContent = !sent.message && v.approval?.label ? `Updated: ${v.approval.label}` : "";
    });
  };

  // note puts on the page what a request filed.
  const note = (s: PlanStarted) => {
    const a = v.approval!;
    if (!a.project.id) Object.assign(a.project, { issue: s.project?.issue, url: s.project?.url });
    for (const f of s.issues ?? []) {
      const is = a.steps.flatMap((x) => x.issues).find((x) => x.index === f.index);
      if (!is || is.filed) continue;
      is.filed = { issue: f.issue, url: f.url };
      v.filed = [...(v.filed ?? []), { index: f.index, toStart: true }];
    }
  };
  const start = async (): Promise<void> => {
    if (!alive()) return;
    pressed = true;
    word = {};
    paint();
    for (let held = 0; ;) {
      const sent = await send<PlanStarted>("start", { hash: v.hash }, (why) => `Start did not finish: ${why}. Start again: nothing is filed twice.`);
      if (!alive()) return;
      if (sent.is && !sent.is.more) {
        leave(sent.is.project?.id);
        return new Promise(() => {}); // the button is busy until the page is gone
      }
      if (sent.is) {
        held = 0;
        note(sent.is);
        word = { text: sent.is.text, whole: true };
        paint();
        continue;
      }
      if (sent.error === "start_running" && ++held <= 10) { // most often this page's own request, cut on its way
        word = { text: "This plan is already being started, maybe in another tab.", whole: true };
        paint();
        await new Promise((done) => setTimeout(done, 3000));
        if (!alive()) return;
        continue;
      }
      if (instead(sent.error)) return;
      word = sent.error === "plan_changed" ? { text: "The plan changed since you read it. Read it again, then start it." }
        : { text: sent.message, bad: true, whole: !!sent.message };
      await reread();
      if (!alive()) return;
      pressed = false;
      return;
    }
  };
  paint();
}
