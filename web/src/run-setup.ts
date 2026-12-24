// SPDX-License-Identifier: Apache-2.0

// The rail's lower half, under the run's path: the Evidence fold, one Run setup disclosure and the
// Links block. Run setup holds how the task was configured, one home per fact: the workflow (its
// card, profile.ts), the merge policy's detail (policy.ts), the run's id, model and effort, the data
// class in words, who drives, the skills each run loaded (room-skills.ts) and the lessons recalled
// (room-lessons.ts). It is closed while a run is on, when the path and the transcript are what a
// reader watches, and open when none is, when how the task was set up is what the next decision
// (merge, retry, step up) rests on; a reader's own toggle stands until a run starts or ends. Links
// is fixed: the issue, the PR, the operator's dashboards, a routine without a workflow card. Every
// string here may be agent- or human-written: all of it enters the DOM as text.

import { outLink } from "./links";
import { personNodes } from "./person";
import type { Snapshot } from "./conn";
import { el } from "./controls";
import { type Dashboard, expandDashboards } from "./dashboards";
import { routineHref, type Summary } from "./summary";

export interface SetupIn {
  roomId: string; summary?: Summary; snap?: Snapshot; driver: string; driverLogin?: string;
  dashboards?: Dashboard[]; // the operator's link templates (GET /api/roomctl); none, no dashboards line
  running: boolean; // a run is on: the disclosure's default is closed
}

export interface RunSetup {
  el: HTMLElement; // div.rail-setup: evidence, the Run setup disclosure, Links
  // The hosts the page renders into: the Evidence fold above, and inside Run setup the workflow
  // card, the merge policy fold, the run skills and the recalled lessons.
  evidence: HTMLElement; profile: HTMLElement; policy: HTMLElement; skills: HTMLElement; lessons: HTMLElement;
  update(i: SetupIn): void;
}

// The data class, in words: which model backends the room's runs may reach (docs/concepts.md).
const DATA_CLASS: Record<string, string> = {
  public: "the runs may use external model providers",
  internal: "the runs use self-hosted models only, with no egress",
};

// epochMs is an RFC 3339 time as epoch milliseconds, undefined when absent or unreadable.
function epochMs(at?: string): string | undefined {
  const ms = at ? Date.parse(at) : NaN;
  return Number.isFinite(ms) ? String(ms) : undefined;
}

// dashboardLinks are the operator's dashboards filled with the room's ids: the run is the summary's
// current or last one, else the history's last, else the state frame's last; the room's lifetime is
// the state frame's, ending "now" until the log is sealed.
export function dashboardLinks(i: SetupIn): { label: string; url: string }[] {
  const s = i.summary;
  const run = s?.status.run?.id || s?.runs?.at(-1)?.id || i.snap?.runs?.at(-1)?.id;
  return expandDashboards(i.dashboards, { room: i.roomId, run, task: s?.status.task,
    created: epochMs(i.snap?.createdAt), ended: epochMs(i.snap?.closedAt) ?? "now" });
}

// runParts is the run's id, model and effort: the present run's, else the last run's (the model is
// its claim's spec.model, the effort what its harness reported), each left out when the log does not
// say it. last is whether it is the last run rather than one present now.
export function runParts(st: Summary["status"]): { id: string; model?: string; effort?: string; last: boolean } | undefined {
  const id = st.run?.id;
  if (id) {
    const m = [st.runModel, st.lastRunModel].find((x) => x?.run === id);
    return { id, model: m?.model, effort: m?.effort, last: false };
  }
  const m = st.lastRunModel;
  return m?.run ? { id: m.run, model: m.model, effort: m.effort, last: true } : undefined;
}

function row(label: string, cls: string, ...value: (string | Node)[]): HTMLElement {
  const r = el("div", { className: `workflow-row ${cls}` });
  const v = el("span", { className: "workflow-value" });
  v.append(...value);
  r.append(el("span", { className: "workflow-label", textContent: label }), v);
  return r;
}

// facts are the run setup's own rows: the run, the data class, the driver.
function facts(i: SetupIn): HTMLElement[] {
  const out: HTMLElement[] = [];
  const st = i.summary?.status;
  const r = st && runParts(st);
  if (r) {
    const v: (string | Node)[] = [el("code", { className: "run-id", textContent: r.id })];
    // The models that served the run, the route its claim asked for on hover; the route alone until one is known.
    const served = i.summary?.runs?.find((x) => x.id === r.id)?.provenance?.servedModels ?? [];
    const model = served.length ? served.join(", ") : r.model;
    const named = model && el("span", { className: "run-model", textContent: model });
    if (named && r.model && !served.includes(r.model)) named.title = `asked for ${r.model}`;
    for (const x of [named, r.effort && el("span", { className: "run-model", textContent: r.effort })]) if (x) v.push(" · ", x);
    out.push(row(r.last ? "Last run" : "Run", "setup-run", ...v));
  }
  if (i.snap?.dataClass) {
    const words = Object.hasOwn(DATA_CLASS, i.snap.dataClass) ? DATA_CLASS[i.snap.dataClass] : "";
    out.push(row("Data", "setup-data", i.snap.dataClass, ...(words ? [el("span", { className: "setup-gloss", textContent: ` — ${words}` })] : [])));
  }
  if (i.driver) {
    out.push(row("Driven by", "setup-driver", ...personNodes(i.driver, { login: i.driverLogin, you: i.snap?.you.principal })));
  }
  return out;
}

// links are the Links block's items: the issue, the PR, a routine the workflow card does not hold,
// the dashboards. Agent-written URLs link only when https (outLink).
function links(i: SetupIn): HTMLElement[] {
  const st = i.summary?.status;
  const out: HTMLElement[] = [];
  const item = (cls: string, ...body: (string | Node)[]) => {
    const li = el("li", { className: cls });
    li.append(...body);
    out.push(li);
  };
  if (st?.issue) item("link-issue", outLink(`Issue #${st.issue.number}`, st.issue.url));
  if (st?.pr) item("link-pr", outLink(`PR #${st.pr.number}`, st.pr.url));
  const routine = i.summary && !st?.profile ? routineHref(i.summary) : undefined;
  if (routine) item("link-routine", "Routine: ", el("a", { href: routine.href, textContent: routine.label }));
  const dash = dashboardLinks(i);
  if (dash.length) {
    const body: (string | Node)[] = ["Dashboards: "];
    dash.forEach((l, n) => body.push(...(n ? [" · "] : []), outLink(l.label, l.url)));
    item("link-dashboards", ...body);
  }
  return out;
}

export function mountRunSetup(): RunSetup {
  const root = el("div", { className: "rail-setup", hidden: true });
  const evidence = el("div", { className: "setup-evidence" });
  const setup = el("details", { className: "run-setup" });
  const sum = el("summary");
  // An h2 in the summary (HTML allows a heading there): the page's outline names the disclosure.
  const label = el("h2", { className: "run-setup-label", textContent: "Run setup" });
  const name = el("span", { className: "run-setup-name" });
  sum.append(label, name);
  const profile = el("div", { className: "setup-workflow" });
  const policy = el("div", { className: "setup-policy" });
  const own = el("div", { className: "workflow-head setup-facts" });
  const skills = el("div", { className: "setup-skills" });
  const lessons = el("div", { className: "setup-lessons" });
  const body = el("div", { className: "run-setup-body" });
  body.append(profile, policy, own, skills, lessons);
  setup.append(sum, body);
  const linkBox = el("section", { className: "rail-links" });
  const head = el("h2", { className: "rail-head", textContent: "Links", id: `rail-links-${++mounted}` });
  linkBox.setAttribute("aria-labelledby", head.id);
  const list = el("ul");
  linkBox.append(head, list);
  root.append(evidence, setup, linkBox);
  let key = "";
  let running: boolean | undefined;
  return {
    el: root, evidence, profile, policy, skills, lessons,
    update(i) {
      // The default follows the run: set when a run starts or ends, never on a refresh.
      if (running !== i.running) {
        running = i.running;
        setup.open = !i.running;
      }
      const st = i.summary?.status;
      const k = JSON.stringify([i.roomId, !!st, st?.run, st?.runModel, st?.lastRunModel, i.summary?.runs, st?.issue, st?.pr, st?.profile?.name,
        st?.source, st?.routine, st?.repository, st?.task, i.summary?.runs?.at(-1)?.id, i.snap?.dataClass, i.snap?.you.principal,
        i.snap?.runs?.at(-1)?.id, i.snap?.createdAt, i.snap?.closedAt, i.driver, i.dashboards]);
      if (k === key) return;
      key = k;
      name.textContent = st?.profile?.name ? ` · ${st.profile.name}` : "";
      own.replaceChildren(...facts(i));
      own.hidden = own.childElementCount === 0;
      const items = links(i);
      list.replaceChildren(...items);
      linkBox.hidden = items.length === 0;
      // Before the state frame and the summary there is nothing to set up: the block stays out.
      root.hidden = own.hidden && linkBox.hidden && !st;
    },
  };
}

let mounted = 0;
