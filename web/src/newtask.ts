// SPDX-License-Identifier: Apache-2.0

// New task form (Task G4): plans a request over the broker's /api/handoffs routes, shows the
// workflow card, the planner's one question when it has one, the issue's title and body, a
// described workflow selector for maintainers, and Plan first. Start files the issue as the
// viewer through their GitHub link; an unlinked viewer sees "Link your GitHub account" and no
// Start button. Every string from the broker enters the DOM as text (T10).

import { actOnTip, fetchAdvice, type Tip } from "./advice-api";
import { outLink } from "./links";
import { usd } from "./format";
import { api, nav, SignInRequired } from "./api";
import { busy as waiting } from "./busy";
import { button, el, labelled, named } from "./controls";
import { icon } from "./icons";
import { fetchInstall } from "./install-banner";
import { keepPlace } from "./keep";
import { uniqueRepositories } from "./repository";

// tipLine is one thing to try, from the last task that went badly on this repository. gone runs once the
// person has answered it. Hiding it says nothing about the tip: it stays in the bell.
function tipLine(tip: Tip, add: (insert: string) => void, gone: () => void, get: typeof fetch): HTMLElement {
  const line = el("p", { className: "hint new-task-tip" });
  line.append(`${tip.startLine} `);
  const end = () => { line.remove(); gone(); };
  line.append(button("Add", "tip-add", () => {
    end();
    void actOnTip(tip, "used", get).catch(() => {});
    add(tip.insert);
  }));
  const close = button("", "tip-hide", end);
  close.setAttribute("aria-label", "Hide the tip");
  close.append(icon("x"));
  line.append(close);
  return line;
}

interface HandoffQuestion {
  text: string;
  recommended?: string;
}

interface HandoffCreateResponse {
  id: string;
  text?: string;
  question?: HandoffQuestion | null;
  ready: boolean;
  workflow?: string;
  budget?: number;
  repository?: string;
  title?: string;
  body?: string;
}

interface WorkflowChoice {
  name: string;
  description?: string;
  ceilingUSD?: number;
  stepUpCeilingUSD?: number;
  path?: string[];
}

interface PlanIssue {
  title?: string;
  body?: string;
  profile?: string;
  outcome?: string;
  outcomeInferred?: boolean;
  outcomeNote?: string;
  roles?: string[];
  suggestion?: { profile?: string; roles?: string[] };
}

interface HandoffIssue {
  index: number;
  title: string;
  body: string;
  dependsOn?: number[];
}

interface HandoffCheckResponse {
  id: string;
  hash: string;
  canStart: boolean;
  canStartWhy?: string;
  maintainer?: boolean;
  workflow?: string;
  linked?: boolean;
  wholePlans?: boolean;
  issues?: HandoffIssue[];
  workflowChoices?: WorkflowChoice[];
  defaultChoice?: WorkflowChoice;
  activeChoice?: WorkflowChoice;
  title?: string;
  body?: string;
  repository?: string;
  project?: HandoffProject;
  filed?: FiledIssue[]; // filed already, by an earlier start from anywhere: a start files only the rest
  approval?: object; // a plan in a project that is read and started on a page of its own (plan-page.ts)
  tip?: Tip;
  plan?: {
    repository?: string;
    budget?: { ceilingUSD?: number };
    issues?: PlanIssue[];
  };
}

interface FiledIssue {
  index: number;
  issue: number;
  url: string;
}

interface HandoffStartIssue {
  index: number;
  issue: number;
  url: string;
  labels?: string[];
  link?: string;
}

// The project a handoff files into, as the broker names it. title is GitHub's text.
interface HandoffProject {
  id: string;
  title: string;
  url: string;
  repository: string;
  issue: number;
}

interface HandoffStartResponse {
  repository: string;
  issue: number;
  url: string;
  labels?: string[];
  viewer?: string;
  issues?: HandoffStartIssue[];
  link?: string;
  project?: HandoffProject;
}

interface RefusalBody {
  error?: string;
  message?: string;
}

// The refusals of a start that may have filed some of the plan's issues before it stopped.
const STOPPED = new Set(["start_failed", "start_unrecorded", "start_running"]);

function outcomeWords(outcome?: string): string {
  switch (outcome) {
    case "plan-first":
      return "a plan to approve, then a pull request";
    case "review":
      return "a review of a pull request";
    case "report":
      return "findings on the issue";
    default:
      return "a pull request";
  }
}

function cardRow(label: string, value: string): HTMLElement {
  const row = el("div", { className: "workflow-row" });
  row.append(
    el("span", { className: "workflow-label", textContent: label }),
    el("span", { className: "workflow-value", textContent: value }),
  );
  return row;
}

// issueCount is how many issues a start files: the whole plan, or its first issue from a broker that files one.
const issueCount = (checked: HandoffCheckResponse): number => checked.wholePlans ? Math.max(checked.issues?.length ?? 0, 1) : 1;

// upTo is what count issues may spend, each one and all together.
const upTo = (eachUSD: number, count: number): string =>
  `up to ${usd(eachUSD * 1e6)}${count > 1 ? ` each, ${usd(eachUSD * count * 1e6)} in all` : ""}`;

export function choiceLabel(c: WorkflowChoice, isDefault: boolean, count = 1): string {
  const parts: string[] = [];
  if (isDefault) parts.push("default");
  if (c.description) parts.push(c.description.replace(/\.$/, ""));
  if (c.ceilingUSD && c.ceilingUSD > 0) parts.push(upTo(c.ceilingUSD, count));
  return parts.length > 0 ? `${c.name} (${parts.join(", ")})` : c.name;
}

// orderWords is an issue's place in its plan and what it starts after: an issue filed already by its number, any other by
// its place.
function orderWords(s: HandoffIssue, count: number, filed: FiledIssue[]): string {
  const after = (s.dependsOn ?? []).map((d) => { const f = filed.find((x) => x.index === d); return f ? `#${f.issue}` : `${d}`; });
  const last = after.pop();
  return `${s.index} of ${count}${last ? ` \u00b7 starts after ${after.length ? `${after.join(", ")} and ` : ""}${last}` : ""}`;
}

function renderPlanCard(checked: HandoffCheckResponse): HTMLElement {
  const section = el("section", { className: "workflow-card" });
  const head = el("div", { className: "workflow-head" });
  const issue = checked.plan?.issues?.[0];
  const wf = issue?.profile || checked.workflow || checked.activeChoice?.name || checked.defaultChoice?.name || "default";
  const pinned = !!issue?.profile;
  const suggested = issue?.suggestion?.profile;
  let reason = pinned ? "pinned by a maintainer" : "this repository's default";
  if (suggested && suggested !== wf) {
    reason += `; the planner suggested ${suggested}`;
  }

  let outcomeVal = outcomeWords(issue?.outcome);
  if (issue?.outcomeInferred && issue.outcome && issue.outcome !== "change") {
    outcomeVal += " (inferred)";
  }
  head.append(cardRow("Outcome", outcomeVal));
  head.append(cardRow("Workflow", `${wf} \u00b7 ${reason}`));

  const choice = checked.activeChoice?.name === wf
    ? checked.activeChoice
    : checked.defaultChoice?.name === wf
      ? checked.defaultChoice
      : checked.workflowChoices?.find((c) => c.name === wf);
  const path = choice?.path?.length
    ? choice.path
    : issue?.roles?.length
      ? [...issue.roles, "CI", "merge gate"]
      : [];
  if (path.length > 0) {
    head.append(cardRow("Will run", path.join(" \u2192 ")));
  }

  // What each issue may spend is its workflow's. The plan's own budget is their sum on the repository's default workflow,
  // whichever one a maintainer picked: it is shown only when the factory did not name the workflow's.
  const count = issueCount(checked);
  const each = choice?.ceilingUSD || 0, stepUp = choice?.stepUpCeilingUSD || 0, sum = checked.plan?.budget?.ceilingUSD || 0;
  if (each > 0) {
    const higher = stepUp > each ? ` \u00b7 ${upTo(stepUp, count)} if ${count > 1 ? "they step" : "it steps"} up` : "";
    head.append(cardRow("Cost", upTo(each, count) + higher));
  } else if (sum > 0) head.append(cardRow("Cost", `up to ${usd(sum * 1e6)}${count > 1 ? " in all" : ""}`));
  if (issue?.outcomeNote) {
    head.append(el("p", { className: "hint", textContent: issue.outcomeNote }));
  }

  section.append(head);
  return section;
}

function linkGitHubNotice(): HTMLElement {
  const p = el("p", { className: "new-task-link-notice" });
  const a = el("a", { href: "/link/github", textContent: "Link your GitHub account" });
  p.append(a, " to start a task from here.");
  return p;
}

export function startRefusalCopy(why?: string): string {
  switch (why) {
    case "no_write":
      return "You do not have write access to this repository on GitHub.";
    case "repository_not_offered":
      return "Starting tasks from here is not offered on this repository.";
    case "not_maintainer":
      return "Only a maintainer of this repository can start a task. File the issue on GitHub and ask a maintainer to label it factory/ready.";
    case "access_unwired":
    case "unverified":
      return "GitHub access could not be verified right now. Retry.";
    default:
      return "This task cannot be started from here.";
  }
}

export async function readRefusal(r: Response): Promise<RefusalBody> {
  try {
    return (await r.json()) as RefusalBody;
  } catch {
    return {};
  }
}

const plannerInvalidCopy =
  "Maku couldn't shape a valid plan for this request. Try rephrasing, pick a repository, or click Plan again.";

function isPlannerInvalid(ref: RefusalBody): boolean {
  return ref.error === "planner_invalid" || (ref.message?.trimStart().startsWith("the plan is not the shape the contract asks for") ?? false);
}

function refusalMessage(ref: RefusalBody, fallback: string): string {
  return isPlannerInvalid(ref) ? plannerInvalidCopy : ref.message || fallback;
}

// offers is each New task form's way to add repositories to its picker.
const offers = new WeakMap<HTMLElement, (names: string[]) => void>();

// addTaskRepositories appends discovered repositories to an already-mounted New task form's picker.
export function addTaskRepositories(form: HTMLElement, names: string[]): void {
  offers.get(form)?.(names);
}

// offerServedRepositories adds every repository the planner serves to form's picker, not only the
// rooms' ones: a developer sees none of those on their first day (developer review gap 9). A list
// that cannot be read leaves the picker as it is.
export async function offerServedRepositories(form: HTMLElement, get: typeof fetch = fetch): Promise<void> {
  const offer = offers.get(form);
  if (!offer) return;
  try {
    const r = await api("/api/handoffs/repositories", {}, get);
    if (r.ok) offer(((await r.json()) as { repositories?: string[] }).repositories ?? []);
  } catch {
    // the rooms' repositories stay offered
  }
}

// TaskProject is the project a New task form files into: its id, and its title, which is GitHub's
// text and enters the DOM as text.
export interface TaskProject {
  id: string;
  title: string;
}

// projectHooks is each New task form's way to take or drop its project, prefill its repository, and say one line.
const projectHooks = new WeakMap<HTMLElement, {
  set: (p: TaskProject | null) => void;
  prefillRepository: (repo: string) => void;
  say: (msg: string) => void;
  restore: () => void;
}>();

// setTaskProject names the project form files into, or with null drops it. The form has no
// project picker: the project page's New task link is the one way in.
export function setTaskProject(form: HTMLElement, p: TaskProject | null): void {
  projectHooks.get(form)?.set(p);
}

// restoreTaskPlan reads again the plan a kept draft was checked into: called when the form opens, so a
// closed form costs no request.
export function restoreTaskPlan(form: HTMLElement): void {
  projectHooks.get(form)?.restore();
}

const taskProjectId = /^[a-z2-7]{8}$/;

// prefillTaskProject reads project id as the viewer may see it and names it on form. A project
// that is closed, gone or unreadable is said in one line, and the task is filed under none: the
// broker would refuse it at Plan. It answers false when the session ended first: the caller keeps
// the project in the address for after the sign-in.
export async function prefillTaskProject(form: HTMLElement, id: string, get: typeof fetch = fetch): Promise<boolean> {
  if (!taskProjectId.test(id)) return true;
  const hooks = projectHooks.get(form);
  if (!hooks) return true;
  try {
    const r = await api(`/api/projects/${encodeURIComponent(id)}`, {}, get);
    if (r.ok) {
      const v = (await r.json()) as { id?: string; title?: string; state?: string; repository?: string };
      if (v.id === id && v.state === "open") {
        hooks.set({ id, title: v.title ?? "" });
        if (v.repository) hooks.prefillRepository(v.repository);
        return true;
      }
    }
  } catch (e) {
    if (e instanceof SignInRequired) return false;
  }
  hooks.set(null); // a kept draft may still name another
  hooks.say("That project is closed, or you cannot read it: this task will be filed under no project.");
  return true;
}

// roomLines are the started tasks whose room each form still waits for.
const roomLines = new WeakMap<HTMLElement, (rows: StartedRoom[]) => void>();
interface StartedRoom { id: string; repository?: string; issue?: number }

// offerTaskRooms gives form the rooms the list just read: a task started there links its room as soon
// as the factory has made it. It costs no request of its own.
export function offerTaskRooms(form: HTMLElement, rows: StartedRoom[]): void {
  roomLines.get(form)?.(rows);
}

// newTaskForm builds the New task planner and confirmation form over POST /api/handoffs,
// POST /api/handoffs/{id}/check and POST /api/handoffs/{id}/start.
// draftKey is where the form's draft waits: sessionStorage, so a reload, Back, a sign-in or a trip to
// link a GitHub account gives it back, and closing the tab drops it.
export const draftKey = "maku.newTask.draft";
// asked is the request the plan was made of: the text may have changed since.
interface TaskDraft { text: string; repository?: string; project?: TaskProject; plan?: string; asked?: string }

function readDraft(store: Storage | undefined): TaskDraft | undefined {
  try {
    const d = JSON.parse(store?.getItem(draftKey) ?? "null") as TaskDraft | null;
    return d && typeof d.text === "string" ? d : undefined;
  } catch { return undefined; }
}

// forgetTaskPlan drops the kept draft whose plan was started on the plan's own page.
export function forgetTaskPlan(id: string): void {
  try { if (readDraft(sessionStorage)?.plan === id) sessionStorage.removeItem(draftKey); } catch { /* storage refused */ }
}

export function newTaskForm(get: typeof fetch = fetch, repos: string[] = [],
  store: Storage | undefined = typeof sessionStorage === "undefined" ? undefined : sessionStorage): HTMLElement {
  const root = el("section", { className: "new-task" });
  root.setAttribute("aria-label", "New task");

  const form = el("form", { className: "new-task-form" });
  const text = named(
    el("textarea", { name: "text", rows: 3, maxLength: 16384, placeholder: "Example: the README's install link answers 404. Point it at the releases page.", required: true }),
    "What should change?",
  );
  const repository = named(el("select", { name: "repository" }), "repository");
  const offer = (names: string[]): void => {
    // One spelling per repository, lower case, whatever case a room or the served list used (#877).
    const keep = repository.value;
    const merged = uniqueRepositories([...repository.options].map((o) => o.value).concat(names));
    repository.replaceChildren(el("option", { value: "", textContent: "Auto (let Maku choose)" }));
    for (const r of merged) repository.append(el("option", { value: r, textContent: r }));
    repository.value = keep;
  };
  offer(repos);
  offers.set(root, offer);
  const planBtn = el("button", { type: "submit", className: "primary", textContent: "Plan" });
  planBtn.dataset.act = "plan-task";

  const controlsRow = el("div", { className: "new-task-row" });
  controlsRow.append(labelled("Repository", repository), planBtn);
  const dueSlot = el("div", { className: "new-task-due" });
  dueSlot.setAttribute("role", "status");
  form.append(labelled("What should change?", text, "field new-task-text"), controlsRow,
    el("p", { className: "hint", textContent: "You review the issue before anything runs." }), dueSlot);

  const notice = el("p", { className: "notice" });
  const liveNotice = el("p", { className: "sr-only" });
  liveNotice.setAttribute("role", "status");
  liveNotice.setAttribute("aria-live", "polite");
  const preview = el("div", { className: "new-task-preview", hidden: true });
  root.append(form, notice, preview, liveNotice);

  let currentId = "";
  let currentChecked: HandoffCheckResponse | undefined;
  let busy = false;

  const setBusy = (on: boolean) => {
    busy = on;
    planBtn.disabled = on;
  };

  // showNotice says msg beside the control it is about: the form, or the button pressed in the plan.
  // keep writes the draft as it stands; forget drops it once its task has started.
  const request = () => JSON.stringify([text.value.trim(), repository.value]);
  let asked = ""; // the request the plan on screen, or on its way, was made of
  let plan = ""; // the handoff the plan on screen is of: a reload reads it again, at no cost
  const forget = () => { try { store?.removeItem(draftKey); } catch { /* storage refused */ } };
  const keep = () => {
    if (!text.value && !repository.value && !project) return forget();
    const d: TaskDraft = { text: text.value, repository: repository.value || undefined, project: project ?? undefined, plan: plan || undefined, asked: plan ? asked : undefined };
    try { store?.setItem(draftKey, JSON.stringify(d)); } catch { /* storage refused: the page still works */ }
  };
  // A plan of another request than the one written now says so, and cannot start.
  const stale = el("p", { className: "new-task-stale", id: "new-task-stale", hidden: true,
    textContent: "The request changed after this plan. Press Plan again to start it." });
  stale.setAttribute("role", "status");
  const checkStale = () => {
    const changed = !!currentChecked && request() !== asked;
    stale.hidden = !changed;
    const start = preview.querySelector<HTMLButtonElement>('[data-act="start-task"]');
    if (!start || start.getAttribute("aria-busy")) return;
    start.disabled = changed;
    if (changed) start.setAttribute("aria-describedby", stale.id);
    else start.removeAttribute("aria-describedby");
  };
  // complete puts a tip's words on their own line at the end of the request, the cursor after them.
  const complete = (insert: string) => {
    const base = text.value.trimEnd();
    text.value = base ? `${base}\n${insert}` : insert;
    text.focus();
    text.setSelectionRange(text.value.length, text.value.length);
    text.dispatchEvent(new Event("input")); // the plan is now of another request, and says so
  };
  // With the repository on Auto, only the first check of a plan brings the tip: another check keeps it.
  let planTip: { plan: string; tip: Tip } | undefined;
  let tips: Tip[] = [];
  let appliedTip: Tip | undefined;
  let tipsLoaded = false;
  const canPrefill = () => !text.value || (!!appliedTip && text.value === appliedTip.insert);
  const syncKeptTip = () => {
    if (!canPrefill()) return;
    const repo = repository.value.toLowerCase();
    const match = repo ? tips.find((t) => t.kept && t.repository.toLowerCase() === repo) : undefined;
    if (match) {
      appliedTip = match;
      text.value = match.insert;
    } else if (appliedTip) {
      text.value = "";
      appliedTip = undefined;
    }
  };
  // showDue shows the chosen repository's tip before Plan: adding its words then costs no second plan. Once
  // answered, hidden or planned without, it is not due again.
  let due: Tip | undefined;
  const reported = new Set<Tip>();
  const endDue = () => {
    if (due) due.atStart = false;
    due = undefined;
    dueSlot.replaceChildren();
  };
  const showDue = () => {
    const repo = repository.value.toLowerCase();
    const mine = tips.filter((t) => t.atStart && t.repository.toLowerCase() === repo);
    due = appliedTip || busy || currentId || plan ? undefined : mine.find((t) => t.kept) ?? mine[0];
    dueSlot.replaceChildren();
    if (!due) return;
    if (!reported.has(due)) void actOnTip(due, "shown", get).catch(() => {});
    reported.add(due);
    dueSlot.append(tipLine(due, complete, () => { endDue(); planBtn.focus(); }, get));
  };
  const syncTips = () => { syncKeptTip(); showDue(); };
  const loadTips = () => {
    if (tipsLoaded) return;
    tipsLoaded = true;
    void fetchInstall(get).then(async (info) => {
      if (!info?.capabilities?.recommendations) return;
      tips = (await fetchAdvice(get)).tips.filter((t) => t.state === "open");
      syncTips();
    }).catch(() => {});
  };
  text.addEventListener("input", () => {
    if (appliedTip && !text.value.includes(appliedTip.insert)) appliedTip = undefined;
    keep();
    checkStale();
  });
  repository.addEventListener("change", () => { syncTips(); keep(); checkStale(); });
  // What a press brought takes the focus, unless the reader went back to writing or on to something else.
  const focusOn = (e: HTMLElement) => {
    const at = document.activeElement;
    if (at && at !== document.body && at !== planBtn && !preview.contains(at)) return;
    e.focus();
  };

  const showNotice = (msg: string, near: HTMLElement = form) => {
    const anchor = root.contains(near) ? near : form;
    if (anchor.nextElementSibling !== notice) anchor.after(notice); // an answer replaces the plan it was pressed in
    notice.textContent = msg;
    liveNotice.textContent = msg;
  };

  // resetDraft discards the persisted draft, active question or checked plan and returns focus to the prompt.
  const resetDraft = () => {
    if (busy) return;
    currentId = "";
    currentChecked = undefined;
    plan = unread = asked = "";
    planTip = undefined;
    appliedTip = undefined;
    text.value = "";
    repository.value = "";
    if (project) {
      project = null;
      projectLine.hidden = true;
      projectName.textContent = "";
    }
    forget();
    showNotice("");
    preview.hidden = true;
    preview.replaceChildren();
    syncTips();
    text.focus();
  };

  const startOverButton = (): HTMLButtonElement => {
    const b = button("Start over", "clear-task", resetDraft);
    b.classList.add("btn-quiet");
    return b;
  };

  // The project the issues are filed under: one read-only line, with the control that drops it.
  let project: TaskProject | null = null;
  const projectLine = el("p", { className: "new-task-project", hidden: true });
  const projectName = el("span", { className: "new-task-project-name" });
  const setProject = (p: TaskProject | null) => {
    project = p;
    projectLine.hidden = !p;
    projectName.textContent = p ? p.title || p.id : "";
    if (currentId) {
      // The plan on screen was made for another project, or for none.
      currentId = "";
      currentChecked = undefined;
      if (preview.contains(notice)) showNotice("");
      preview.hidden = true;
      preview.replaceChildren();
    }
    plan = unread = "";
    keep();
  };
  const dropProject = button("Remove", "remove-project", () => setProject(null));
  dropProject.setAttribute("aria-label", "Remove the project: file this task under no project");
  projectLine.append("Project: ", projectName, " ", dropProject);
  form.insertBefore(projectLine, controlsRow);
  const prefillRepository = (repo: string) => {
    const normalized = uniqueRepositories([repo])[0];
    if (!normalized || repository.value !== "") return;
    offer([normalized]);
    repository.value = normalized;
    syncTips();
    keep();
    checkStale();
  };
  let unread = ""; // the kept draft's plan, until the form opens
  projectHooks.set(root, { set: setProject, prefillRepository, say: showNotice, restore: () => {
    loadTips();
    if (!unread) return;
    currentId = unread;
    unread = "";
    void checkHandoff(currentId, {}, false);
  } });

  // renderReady leads to the page of a plan that has its own, at once when the plan has just arrived.
  const renderReady = (checked: HandoffCheckResponse, arrived: boolean) => {
    currentChecked = checked;
    plan = checked.id;
    keep(); // the way back from there ends here
    const href = `/plans/${encodeURIComponent(plan)}`;
    const line = el("p", { className: "new-task-filed", textContent: "The plan is ready. " });
    line.append(el("a", { href, textContent: "Read it, then start it" }));
    const actions = el("div", { className: "new-task-actions" });
    actions.append(startOverButton());
    preview.hidden = false;
    preview.replaceChildren(line, stale, actions);
    checkStale();
    if (arrived) nav.go(href);
  };

  const renderNotLinked = () => {
    preview.hidden = false;
    preview.replaceChildren(linkGitHubNotice());
  };

  const renderQuestion = (h: HandoffCreateResponse) => {
    preview.hidden = false;
    const box = el("div", { className: "new-task-question" });
    const q = h.question!;
    box.append(el("p", { className: "new-task-q-text", textContent: q.text }));
    const recommended = q.recommended?.trim() ?? "";
    if (recommended) {
      box.append(el("p", { className: "hint", textContent: `Recommended: ${recommended}` }));
    }
    const row = el("form", { className: "new-task-q-actions" });
    const answerInput = named(
      el("input", { name: "answer", type: "text", autocomplete: "off", placeholder: "Your answer" }),
      "Answer",
    );
    const answerBtn = el("button", { type: "submit", className: "primary", textContent: "Answer" });
    answerBtn.dataset.act = "answer-handoff";
    row.onsubmit = (e) => {
      e.preventDefault();
      if (busy) return;
      const val = answerInput.value.trim();
      if (!val) {
        showNotice("Enter an answer first.", row);
        answerInput.focus();
        return;
      }
      void waiting(answerBtn, "Answering…", () => continueHandoff({ id: h.id, answer: val }, row));
    };
    row.append(answerInput, answerBtn);
    if (recommended) {
      const acceptBtn = button("Accept recommendation", "accept-rest", () => {
        if (busy) return;
        void waiting(acceptBtn, "Answering…", () => continueHandoff({ id: h.id, acceptRest: true }, row));
      });
      row.append(acceptBtn);
    }
    row.append(startOverButton());
    box.append(row);

    const kids: HTMLElement[] = [box];
    if (h.title || h.body) kids.push(...repoLine(h.repository), renderDraft(h.title, h.body));
    preview.replaceChildren(...kids);
    focusOn(answerInput);
  };

  // repoLine says which repository a plan is for: Maku may have chosen it.
  const repoLine = (repo?: string): HTMLElement[] => repo ? [el("p", { className: "hint new-task-repo", textContent: repo })] : [];

  // renderDraft is one issue: its title and its place in the plan, and its text on a click.
  const renderDraft = (title = "", body = "", place = "", index = 0): HTMLDetailsElement => {
    const draft = el("details", { className: "new-task-draft" });
    draft.dataset.keep = `draft:${index}`;
    const row = el("summary");
    row.append(el("h3", { className: "new-task-title", textContent: title }));
    if (place) row.append(el("span", { className: "new-task-slice-meta", textContent: place }));
    draft.append(row, el("pre", { className: "new-task-body", textContent: body }));
    return draft;
  };

  // What is filed of a plan, with links: "2 of 3 issues are filed: #101 and #102."
  const filedLine = (filed: FiledIssue[], total: number): HTMLElement => {
    const said = filed.length >= total ? "This plan is filed: " : `${filed.length} of ${total} issues ${filed.length > 1 ? "are" : "is"} filed: `;
    const line = el("p", { className: "new-task-filed", textContent: said });
    filed.forEach((f, i) => {
      if (i > 0) line.append(i === filed.length - 1 ? " and " : ", ");
      line.append(outLink(`#${f.issue}`, f.url));
    });
    line.append(".");
    return line;
  };

  const renderChecked = (checked: HandoffCheckResponse, arrived: boolean) => {
    currentChecked = checked;
    const filed = checked.filed ?? [];
    const total = issueCount(checked);
    const allFiled = filed.length >= total;
    plan = allFiled ? "" : checked.id; // a filed plan is done with: the next visit starts afresh
    keep();
    preview.hidden = false;
    const head = el("h2", { className: "new-task-plan-title", textContent: "The plan", tabIndex: -1 });
    const kids: HTMLElement[] = [head, renderPlanCard(checked)];
    if (checked.tip) planTip = { plan: checked.id, tip: checked.tip };
    if (planTip?.plan === checked.id) kids.push(tipLine(planTip.tip, complete, () => { planTip = undefined; planBtn.focus(); }, get));
    const issue = checked.plan?.issues?.[0];
    const repoName = checked.repository || checked.plan?.repository;
    const multiSlices = checked.wholePlans && (checked.issues?.length ?? 0) > 1 ? checked.issues! : null;
    if (filed.length > 0) kids.push(filedLine(filed, total));
    if (allFiled) {
      kids.push(stale);
      keepPlace(preview, () => preview.replaceChildren(...kids));
      checkStale();
      if (arrived) focusOn(head);
      return;
    }
    kids.push(...repoLine(repoName));
    if (multiSlices && filed.length === 0) {
      kids.push(el("p", { className: "hint new-task-slice-summary",
        textContent: `Maku files ${total} issues. Each one starts when the ones it waits for have merged.` }));
    }
    const drafts = multiSlices
      ? multiSlices.filter((s) => !filed.some((f) => f.index === s.index)).map((s, i) => renderDraft(s.title, s.body, orderWords(s, total, filed), s.index ?? i))
      : [renderDraft(checked.title || issue?.title, checked.body || issue?.body)];
    const list = el("div", { className: "new-task-issues" });
    list.append(...drafts);
    kids.push(list);
    if (checked.project) {
      kids.push(el("p", {
        className: "hint new-task-project-note",
        textContent: `${multiSlices ? "Each issue" : "The issue"} will be filed under the project ${checked.project.title || checked.project.id}.`,
      }));
    }

    // A plan with a filed issue does not change any more.
    if (filed.length === 0) kids.push(planOptions(checked));

    const actions = el("div", { className: "new-task-actions" });
    const unlinked = checked.linked === false || checked.canStartWhy === "not_linked";
    if (unlinked) {
      actions.append(linkGitHubNotice());
    } else if (!checked.canStart) {
      actions.append(el("p", { className: "hint", textContent: startRefusalCopy(checked.canStartWhy) }));
    } else {
      const startLabel = filed.length > 0 ? "File the rest" : multiSlices ? `Start all ${multiSlices.length}` : "Start";
      const startBtn = button(startLabel, "start-task", () => {
        if (busy || !currentChecked || request() !== asked) return;
        const { id, hash } = currentChecked;
        void waiting(startBtn, "Starting…", () => startHandoff(id, hash, startBtn)).then(checkStale);
      });
      startBtn.classList.add("primary");
      actions.append(startBtn);
    }
    actions.append(startOverButton());
    kids.push(stale, actions);
    keepPlace(preview, () => preview.replaceChildren(...kids));
    checkStale();
    if (arrived) focusOn(head);
  };

  // The two choices a plan still has before anything of it is filed: its workflow and "Plan first".
  const planOptions = (checked: HandoffCheckResponse): HTMLElement => {
    const issue = checked.plan?.issues?.[0];
    const opts = el("div", { className: "new-task-options" });
    const choices = checked.workflowChoices ?? [];
    const defaultWF = checked.defaultChoice?.name || checked.workflow || "";
    const activeWF = issue?.profile || checked.workflow || defaultWF;
    if (checked.maintainer && choices.length > 1) {
      const wfSelect = named(el("select", { name: "workflow" }), "Workflow");
      wfSelect.dataset.keep = "workflow";
      for (const c of choices) {
        const opt = el("option", { value: c.name, textContent: choiceLabel(c, c.name === defaultWF, issueCount(checked)) });
        if (c.name === activeWF) opt.selected = true;
        wfSelect.append(opt);
      }
      wfSelect.onchange = () => {
        if (busy) return;
        void checkHandoff(checked.id, { workflow: wfSelect.value });
      };
      opts.append(labelled("Workflow", wfSelect));
    }

    const planFirstInput = named(
      el("input", { type: "checkbox", name: "planFirst", checked: issue?.outcome === "plan-first" }),
      "Plan first",
    );
    planFirstInput.dataset.keep = "plan-first";
    planFirstInput.onchange = () => {
      if (busy) return;
      void checkHandoff(checked.id, { outcome: planFirstInput.checked ? "plan-first" : "change" });
    };
    const planFirstLabel = el("label", { className: "new-task-check" });
    planFirstLabel.append(planFirstInput, " Plan first");
    opts.append(planFirstLabel);
    return opts;
  };

  const checkHandoff = async (id: string, body: { workflow?: string; outcome?: string } = {}, arrived = false) => {
    setBusy(true);
    showNotice("");
    try {
      const r = await api(`/api/handoffs/${encodeURIComponent(id)}/check`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body),
      }, get);
      if (!r.ok) {
        const ref = await readRefusal(r);
        if (ref.error === "not_linked") {
          renderNotLinked();
          return;
        }
        showNotice(refusalMessage(ref, `Could not check the plan (${r.status}).`));
        return;
      }
      const checked = (await r.json()) as HandoffCheckResponse;
      if (checked.approval) renderReady(checked, arrived);
      else renderChecked(checked, arrived);
    } catch (err) {
      if (!(err instanceof SignInRequired)) {
        showNotice(`Could not check the plan: ${err instanceof Error ? err.message : String(err)}`);
      }
    } finally {
      setBusy(false);
    }
  };

  const continueHandoff = async (payload: Record<string, unknown>, near?: HTMLElement) => {
    setBusy(true);
    showNotice("");
    try {
      const r = await api("/api/handoffs", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(payload),
      }, get);
      if (!r.ok) {
        const ref = await readRefusal(r);
        if (ref.error === "not_linked") {
          renderNotLinked();
          return;
        }
        showNotice(refusalMessage(ref, `Could not plan the task (${r.status}).`), near);
        return;
      }
      const h = (await r.json()) as HandoffCreateResponse;
      currentId = h.id;
      if (!h.ready && h.question) {
        renderQuestion(h);
        return;
      }
      await checkHandoff(h.id, {}, true);
    } catch (err) {
      if (!(err instanceof SignInRequired)) {
        showNotice(`Could not plan the task: ${err instanceof Error ? err.message : String(err)}`, near);
      }
    } finally {
      setBusy(false);
    }
  };

  // Where the task's work shows: the room once the list has it, until then the list, which will.
  const roomLine = (started: HandoffStartResponse): HTMLElement => {
    const p = el("p", { className: "new-task-room" });
    p.setAttribute("role", "status");
    const wanted = (started.issues?.length ? started.issues : [started]).map((i) => i.issue);
    const repo = started.repository.toLowerCase();
    p.append("Its room opens when the factory takes the issue, usually within a minute. ",
      el("a", { href: `/?repo=${encodeURIComponent(repo)}`, textContent: "See this repository's rooms" }));
    const found = new Map<number, string>();
    roomLines.set(root, (rows) => {
      const before = found.size;
      for (const r of rows) if (r.issue && wanted.includes(r.issue) && r.repository?.toLowerCase() === repo) found.set(r.issue, r.id);
      if (found.size === before) return;
      p.replaceChildren(...wanted.filter((n) => found.has(n)).flatMap((n) =>
        [el("a", { href: `/r/${encodeURIComponent(found.get(n)!)}`, textContent: `Open the room of #${n}` }), " "]));
      if (found.size === wanted.length) roomLines.delete(root);
    });
    return p;
  };

  const startHandoff = async (id: string, hash: string, near?: HTMLElement) => {
    setBusy(true);
    showNotice("");
    try {
      const payload: { hash: string } = { hash };
      const r = await api(`/api/handoffs/${encodeURIComponent(id)}/start`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(payload),
      }, get);
      if (!r.ok) {
        const ref = await readRefusal(r);
        if (ref.error === "not_linked") {
          renderNotLinked();
          return;
        }
        let said = isPlannerInvalid(ref) ? plannerInvalidCopy : ref.message;
        let beside = near;
        if (ref.error && STOPPED.has(ref.error)) {
          await checkHandoff(id); // GitHub has some of the issues: the plan shows which, with links
          if (ref.error === "start_failed" && currentChecked?.filed?.length) said = "GitHub did not take the next issue.";
          beside = preview.querySelector<HTMLElement>('button[data-act="start-task"]') ?? near;
          if (beside) focusOn(beside);
        }
        showNotice(said || `Could not start the task (${r.status}).`, beside);
        return;
      }
      const started = (await r.json()) as HandoffStartResponse;
      const done = el("p", { className: "new-task-filed" });
      if (started.issues && started.issues.length > 1) {
        done.append("Filed and started ");
        started.issues.forEach((it, idx) => {
          if (idx > 0) done.append(", ");
          done.append(outLink(`#${it.issue}`, it.url));
        });
        done.append(` on ${started.repository}.`);
      } else {
        done.append("Filed and started ", outLink(`#${started.issue}`, started.url), ` on ${started.repository}.`);
      }
      done.tabIndex = -1;
      const shown: HTMLElement[] = [done, roomLine(started)];
      if (started.project) {
        const name = started.project.title || started.project.id;
        const all = started.issues && started.issues.length > 1 ? started.issues : [{ issue: started.issue, url: started.url, link: started.link }];
        const failed = all.filter((it) => it.link === "project_link_failed"); // one filed by an earlier start says nothing
        const note = el("p", { className: "new-task-filed-project" });
        if (failed.length === 0) {
          note.append("Filed under the project ", outLink(name, started.project.url), ".");
        } else {
          // The issues are filed: only their link under the umbrella issue is missing.
          note.append("Not linked under the project: ");
          failed.forEach((it, idx) => {
            if (idx > 0) note.append(", ");
            note.append(outLink(`#${it.issue}`, it.url));
          });
          note.append(`. Add ${failed.length > 1 ? "them" : "it"} as a sub-issue of `, outLink(name, started.project.url), " on GitHub.");
        }
        shown.push(note);
      }
      preview.replaceChildren(...shown);
      focusOn(done);
      text.value = "";
      plan = "";
      forget();
      currentId = "";
      currentChecked = undefined;
    } catch (err) {
      if (!(err instanceof SignInRequired)) {
        showNotice(`Could not start the task: ${err instanceof Error ? err.message : String(err)}`, near);
      }
    } finally {
      setBusy(false);
    }
  };

  form.onsubmit = (e) => {
    e.preventDefault();
    if (busy) return;
    const prompt = text.value.trim();
    if (!prompt) {
      showNotice("Describe what should change first.");
      text.focus();
      return;
    }
    const payload: Record<string, string> = { text: prompt };
    if (repository.value) payload.repository = repository.value;
    if (project) payload.project = project.id;
    currentId = "";
    currentChecked = undefined;
    plan = unread = "";
    asked = request();
    keep(); // the text may have come without an input event
    const usedTip = appliedTip && text.value.includes(appliedTip.insert) ? appliedTip : undefined;
    if (usedTip) usedTip.kept = usedTip.atStart = false;
    appliedTip = undefined;
    endDue();
    void waiting(planBtn, "Planning…", async () => {
      if (usedTip) await actOnTip(usedTip, "used", get).catch(() => {});
      await continueHandoff(payload);
    });
  };

  const draft = readDraft(store);
  if (draft) {
    text.value = draft.text;
    if (draft.repository) {
      offer([draft.repository]);
      repository.value = uniqueRepositories([draft.repository])[0] ?? "";
    }
    if (draft.project) setProject(draft.project);
    plan = unread = draft.plan ?? "";
    asked = draft.asked ?? request();
    keep();
  }

  // Expose the active handoff id for debugging if needed.
  void currentId;
  return root;
}
