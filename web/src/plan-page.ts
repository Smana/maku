// SPDX-License-Identifier: Apache-2.0

// One page to approve a plan (/plans/{id}): its project's page before the project runs. The steps, their order, the
// amounts and the words are the broker's: the page adds nothing up. Titles and texts are somebody's words, set as text,
// never as markup.

import { api, SignInRequired } from "./api";
import { el } from "./controls";
import { usd } from "./format";
import { icon } from "./icons";
import { INTROS } from "./intros";
import { outLink } from "./links";
import { readRefusal } from "./newtask";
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

// planRoute reads a plan's page out of a path: its id, or "" for any other path.
export const planRoute = (pathname: string): string => pathname.match(/^\/plans\/([^/]+)$/)?.[1] ?? "";

// A plan in a project is read and changed in one place. projects=1 says that this page can show it.
const CHECK = "check?projects=1";

// issueItem is one issue: a line that opens on what it waits for and its text.
function issueItem(is: PlanIssue, v: PlanCheck, a: PlanApproval): HTMLLIElement {
  const name = repoIn(a.project.repository, is.repository) + (is.filed ? `#${is.filed.issue}` : "");
  const line = el("summary");
  line.append(el("span", { className: "project-ref", textContent: name }), el("span", { className: "project-title", textContent: is.title }),
    el("span", { className: "plan-cost", textContent: dotted(is.workflow, is.outcome?.replace("-", " ") ?? "", usd(is.microUSD)) }));
  const open = el("div", { className: "plan-open" });
  if (is.waits) {
    const waits = el("p", { className: "plan-waits" });
    waits.append(icon("hourglass"), el("span", { textContent: is.waits }));
    open.append(waits);
  }
  if (is.filed) open.append(onGitHub(name, is.filed.url));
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

// planBody is the page: the project, then the steps as the project's page shows them.
function planBody(v: PlanCheck, a: PlanApproval): Node[] {
  const home = a.project.repository;
  const issues = a.steps.flatMap((s) => s.issues);
  const steps = el("ol", { className: "rooms project-steps" });
  steps.append(...a.steps.flatMap((s) => {
    const li = el("li", { className: "project-step" });
    const list = el("ul", { className: "plan-issues" });
    list.append(...s.issues.map((is) => issueItem(is, v, a)));
    li.append(markOf(String(s.number)), el("h2", { className: "project-step-name", textContent: `Step ${s.number}` }), list);
    return [...(s.releases ?? []).map((r) => releaseItem(r, s.number, home)), li];
  }));
  // One width for the repositories' names, the longest one's, so that the titles line up from step to step.
  const names = issues.map((is) => repoIn(home, is.repository).length + (is.filed ? `#${is.filed.issue}`.length : 0));
  steps.style.setProperty("--plan-ref", `${Math.min(Math.max(0, ...names), 24)}ch`);
  return [projectPart(a.project), steps];
}

// mountPlan renders /plans/{id}.
export async function mountPlan(app: HTMLElement, id: string, get: typeof fetch = fetch, theme?: ThemeController): Promise<void> {
  const shell = mountShell(app, { section: "projects", title: "Plan", crumbs: [{ label: "Projects", href: "/projects" }, { label: "Plan" }], intro: INTROS.plan, get, theme });
  shell.main.append(loadingSkeleton("Loading the plan"));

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
  const instead = (error?: string): boolean => {
    const page = error === "handoff_expired" ? emptyState({ title: "No such plan", action: el("a", { href: "/projects", textContent: "All projects" }),
      body: "A plan is for the person who asked for it, and is kept for 24 hours. Ask your coding agent to hand it off again." })
      : error === "not_linked" ? emptyState({ title: "Link your GitHub account", action: el("a", { href: "/link/github", textContent: "Link your GitHub account" }),
        body: "Maku reads there what you may start. Then open this page again." }) : undefined;
    if (page) shell.main.replaceChildren(page);
    return !!page;
  };
  const first = await send<PlanCheck>(CHECK, {}, (why) => `This plan is unavailable: ${why}.`);
  if (instead(first.error)) return;
  if (!first.is) return shell.main.replaceChildren(renderFetchError(first.message ?? "Signed out.", () => void mountPlan(app, id, get, theme)));
  const v = first.is, a = v.approval;
  if (!a) {
    return shell.main.replaceChildren(emptyState({ title: "This plan makes no project", action: el("a", { href: "/?new=1", textContent: "New task" }),
      body: "Start it where it was made: in New task, or from your coding agent." }));
  }
  const title = a.project.id ? `Add to ${a.project.title}` : a.project.title;
  document.title = tabTitle(title);
  shell.header.querySelector("h1")!.textContent = title;
  const body = el("div", { className: "project plan" });
  body.append(...planBody(v, a));
  shell.main.replaceChildren(body);
}
