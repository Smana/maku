# The Page that Approves a Project Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** You read a whole plan on one page before you pay for it: its issues by step, in several repositories, each with its workflow and the most it may cost. One button files them, links them and starts them.

**Before this plan:** the first plan of phase 4, [One Handoff for Several Repositories](2026-12-31-projects-that-run-phase4-one-handoff-plan.md), must be merged. Release both together: its answers link to this page.

**Architecture:** The page is `/plans/{id}`, and it is the project's page before the project runs. The broker answers with the steps, the releases between them, the amounts and every sentence. The browser draws them, with the same pieces as the project's page, and adds nothing up. Each choice is sent at once, and the answer is the whole plan again. The press calls the start until the broker says that everything is filed, linked and started. Then the project's own page takes over.

**Tech Stack:** TypeScript without a framework, vitest with jsdom, esbuild. No Go changes.

**Spec:** [2026-12-31-projects-that-run-design.md](../specs/2026-12-31-projects-that-run-design.md), phase 4: "One handoff for several repositories". Decisions PJ4, PJ6, PJ11 and PJ13.

**How to read the diffs:** they were applied and tested in a throwaway copy of `f206a52d` with the seven workflow fixes, phases 1 to 3 of the projects and the first plan of phase 4 applied, in this order. This plan starts on 1 April 2027 or later: check it against the code of that day first, keep the intent and adjust the lines. Save a diff to a file and use `git apply`, or type it.

## Global Constraints

- Every new `.ts` file starts with `// SPDX-License-Identifier: Apache-2.0`.
- The failing test comes first.
- The browser computes no order, no amount and no sum. They come from the broker, with their words.
- Nobody starts at an amount they have not read: a press carries the plan's hash, and waits while a choice is on its way.
- No dialog and no second question. The button says what it starts and what that may cost.
- Titles and texts are somebody's words. They are set as text, never as markup.
- `web/DESIGN.md` holds: one marker for every fold, tokens for every colour and size, and no page that scrolls sideways at 390 px.
- After a change in `web/src`, run `npm run build` in `web/` and commit `internal/humanapi/ui/dist/` in the same commit. The bundle is not shown here.
- Web commands need `web/node_modules`: run `npm ci --no-audit --no-fund` in `web/` once.
- Reader pages have a word limit, and three of them are close to it. Run `bash hack/docs.sh` after a change.
- Never run a command with `HOME=...` or `env -i`. One heavy command at a time: the whole vitest suite, `task check`.
- Commit messages and pull request text are in English, with no co-author line.
- Copy, exactly:
  - From the broker, shown as it comes: "Start 7 issues, up to $35.70", "3 of 8 filed", and what Start does
  - On the page: "Read the plan, then start it. To change an issue's text, ask your coding agent.", "not in this Start", "Starting…"
  - After a press: "The plan changed since you read it. Read it again, then start it.", "This plan is already being started, maybe in another tab.", "Start did not finish: …. Start again: nothing is filed twice."
  - When a choice fails: "The plan is not changed: …. Try again."
  - In place of a plan: "No such plan", "Link your GitHub account", "This plan makes no project"
  - In New task: "The plan is ready. Read it, then start it"

## From a plan to its project

```mermaid
flowchart LR
  agent["Your coding agent,<br/>or New task"] -->|"the plan's link"| page["/plans/{id}:<br/>the steps, the amounts"]
  page -->|"a choice: check"| broker["Broker: steps,<br/>amounts and words"]
  broker -->|"the whole plan again"| page
  page -->|"one press: start"| filing["3 of 8 filed"]
  filing -->|"more to do: start again"| filing
  filing -->|"stopped: what is filed,<br/>press again for the rest"| page
  filing -->|"all started"| project["/projects/{id}"]
```

## File map

| File | Responsible for |
|---|---|
| `web/src/plan-page.ts` (new) | The page: the plan by step, the choices, the press and what comes after |
| `web/src/projects.ts` | `repoIn`, `dotted`, `markOf` and `releaseItem`, shared so that both pages look the same |
| `web/src/newtask.ts` | The way from New task to the page, and the words both share |
| `web/src/api.ts`, `web/src/busy.ts` | Going to a page that replaces this one, and a focus that does not move what you read |
| `web/src/main.ts`, `web/src/intros.ts` | The route, and the sentence on top |
| `web/src/app.css`, `web/DESIGN.md` | How it looks, and the rules for it |
| `website/content/docs/use/` | Where a plan is read and started |

## Task 1: The plan's page shows a project before it runs

**Files:**
- Create: `web/src/plan-page.ts`
- Modify: `web/src/projects.ts`, `web/src/newtask.ts`, `web/src/main.ts`, `web/src/intros.ts`, `web/src/app.css`, `web/DESIGN.md`
- Test: `web/test/plan-page.test.ts` (new)

**Interfaces:**
- Consumes, from the first plan of phase 4:
  - `GET /plans/{id}`, which serves the app
  - `POST /api/handoffs/{id}/check?projects=1` with `{}`. The answer has `id`, `hash`, `canStart`, `canStartWhy`, `issues[]` with `index` and `body`, `filed[]` with `index` and `toStart`, and `approval`
  - `approval` is `projectwire.Plan` (`internal/projectwire/plan.go`):

    ```go
    type Plan struct {
    	Project      PlanProject      `json:"project"`
    	Steps        []PlanStep       `json:"steps"`
    	Repositories []PlanRepository `json:"repositories"`
    	Issues       int              `json:"issues"`
    	MicroUSD     int64            `json:"microUSD"`
    	Does         []string         `json:"does,omitempty"`
    	Label        string           `json:"label,omitempty"`
    	Started      bool             `json:"started,omitempty"`
    }
    ```

    with `PlanProject{ID, Title, Body, Repository, URL, Issue}`, `PlanStep{Number, Releases []Release, Issues []PlanIssue}`, `PlanIssue{Index, Repository, Title, Workflow, MicroUSD, Outcome, Waits, Filed *PlanFiled}`, `PlanFiled{Issue, URL}`, `PlanRepository{Repository, CanStart, CanStartWhy, Starters, Workflows []PlanWorkflow}` and `PlanWorkflow{Name, Description, MicroUSD}`
  - Refusals, `{error, message}`: `404 handoff_expired`, `403 not_linked`, `403 no_write`, and those of a project, such as `409 project_paused`
- Consumes, from phase 3: `releaseItem(r: ProjectRelease, step: number, home: string): HTMLLIElement`
- Produces:
  - `planRoute(pathname: string): string`, a plan's id or `""`
  - `mountPlan(app: HTMLElement, id: string, get?: typeof fetch, theme?: ThemeController): Promise<void>`
  - the types `PlanCheck`, `PlanApproval`, `PlanRepository`, `PlanStep` and `PlanIssue`
  - `readRefusal(r: Response): Promise<RefusalBody>`, exported from `newtask.ts`

- [ ] **Step 1: Write the failing test**

````diff
new file mode 100644
--- /dev/null
+++ b/web/test/plan-page.test.ts
@@ -0,0 +1,143 @@
+// SPDX-License-Identifier: Apache-2.0
+
+import { afterEach, describe, expect, it, vi } from "vitest";
+import { mountPlan, planRoute, type PlanApproval, type PlanCheck, type PlanIssue } from "../src/plan-page";
+
+const P = "acme/platform", W = "acme/web";
+const WORKFLOWS = [
+  { name: "standard", description: "One implementer, one reviewer.", microUSD: 5_100_000 },
+  { name: "quick", description: "One implementer.", microUSD: 1_020_000 },
+];
+const issue = (index: number, repository: string, title: string, over: Partial<PlanIssue> = {}): PlanIssue =>
+  ({ index, repository, title, workflow: "standard", microUSD: 5_100_000, ...over });
+const filedAs = (n: number, repository = P) => ({ issue: n, url: `https://github.com/${repository}/issues/${n}` });
+const DOES = "Maku files an umbrella issue and 3 issues in 2 repositories, links them in this order, and starts each one when its turn comes.";
+
+// Three issues of two repositories in three steps; one is for each of the changes a test makes.
+function approval(over: Partial<PlanApproval> = {}, issues: Record<number, Partial<PlanIssue>> = {}): PlanApproval {
+  return {
+    project: { title: "Runs on <b>spot</b> nodes", body: "Light tasks run on <b>spot</b> nodes.", repository: P },
+    steps: [
+      { number: 1, issues: [issue(1, P, "runs: the pool", issues[1])] },
+      { number: 2, issues: [issue(2, P, "page: show the node", { waits: "Waits for “runs: the pool”", ...issues[2] })] },
+      { number: 3, releases: [{ repository: P, state: "waiting", title: "You release platform", text: "once 1 of its 2 issues is merged.", waitedBy: 1 }],
+        issues: [issue(3, W, "<i>factory</i>: light tasks", { waits: "Waits for a platform release with “runs: the pool”", ...issues[3] })] },
+    ],
+    repositories: [{ repository: P, canStart: true, workflows: WORKFLOWS }, { repository: W, canStart: true, workflows: WORKFLOWS }],
+    issues: 3, microUSD: 15_300_000, does: [DOES], label: "Start 3 issues, up to $15.30", ...over,
+  };
+}
+const check = (a: PlanApproval | undefined = approval(), over: Partial<PlanCheck> = {}): PlanCheck => ({
+  id: "h1", hash: "sha256:1", canStart: true, approval: a,
+  issues: [1, 2, 3].map((index) => ({ index, body: `## Goal\nIssue ${index} says <b>why</b>.` })), ...over,
+});
+
+type Answer = PlanCheck | { status: number; body: unknown } | Error;
+const no = (status: number, error: string, message = "") => ({ status, body: { error, message } });
+
+// broker answers the plan's check from a list, in order, and keeps what was asked.
+function broker(checks: Answer[]) {
+  const calls: { url: string; body: Record<string, unknown> }[] = [];
+  const get = (async (input: RequestInfo | URL, init?: RequestInit) => {
+    const url = String(input);
+    if (!url.startsWith("/api/handoffs/")) return new Response("", { status: 404 });
+    calls.push({ url, body: JSON.parse(String(init?.body)) as Record<string, unknown> });
+    const next = checks.shift();
+    if (!next) throw new Error(`no answer left for ${url}`);
+    if (next instanceof Error) throw next;
+    return "status" in next ? new Response(JSON.stringify(next.body), { status: next.status }) : new Response(JSON.stringify(next));
+  }) as typeof fetch;
+  return { get, calls };
+}
+
+async function page(b: ReturnType<typeof broker>): Promise<HTMLElement> {
+  const app = document.createElement("div");
+  document.body.append(app);
+  await mountPlan(app, "h1", b.get);
+  return app;
+}
+const text = (e: Element | null | undefined) => e?.textContent?.replace(/\s+/g, " ").trim() ?? "";
+const row = (app: HTMLElement, n: number) => app.querySelector<HTMLElement>(`.plan-issue[data-keep="issue ${n}"]`)!;
+
+afterEach(() => document.body.replaceChildren());
+
+describe("planRoute", () => {
+  it("reads a plan's id out of its path alone", () => {
+    expect(["/plans/h1", "/plans/", "/plans", "/plans/h1/x", "/projects/h1"].map(planRoute)).toEqual(["h1", "", "", "", ""]);
+  });
+});
+
+describe("a plan's page", () => {
+  it("is its project's page before it runs", async () => {
+    const b = broker([check()]);
+    const app = await page(b);
+    expect(b.calls).toEqual([{ url: "/api/handoffs/h1/check?projects=1", body: {} }]);
+    expect(app.querySelector("h1")?.textContent).toBe("Runs on <b>spot</b> nodes"); // somebody's words, as text
+    expect(document.title).toBe("Runs on <b>spot</b> nodes · Maku");
+    expect(text(app.querySelector(".breadcrumb"))).toBe("Projects/Plan");
+    expect([...app.querySelectorAll(".project-steps > li")].map((li) => text(li.querySelector(".project-step-name") ?? li.querySelector("p"))))
+      .toEqual(["Step 1", "Step 2", "You release platform once 1 of its 2 issues is merged.", "Step 3"]);
+    expect([...app.querySelectorAll(".plan-issue summary")].map((s) => [...s.children].map(text))).toEqual([
+      ["platform", "runs: the pool", "standard · $5.10"],
+      ["platform", "page: show the node", "standard · $5.10"],
+      ["web", "<i>factory</i>: light tasks", "standard · $5.10"],
+    ]);
+    expect(app.querySelector("main b, main i")).toBeNull();
+  });
+
+  it("opens an issue on what it waits for and its text, and the umbrella issue on its own", async () => {
+    const app = await page(broker([check()]));
+    expect(text(row(app, 1).querySelector(".plan-waits"))).toBe("");
+    expect(text(row(app, 3).querySelector(".plan-waits"))).toBe("Waits for a platform release with “runs: the pool”");
+    expect(row(app, 3).querySelector("pre")?.textContent).toBe("## Goal\nIssue 3 says <b>why</b>.");
+    expect([...app.querySelectorAll("details")].some((d) => d.open)).toBe(false); // one line each, until it is asked for
+    const umbrella = app.querySelector(".plan-umbrella")!;
+    expect([...umbrella.children].map(text)).toEqual(["The umbrella issue, in acme/platform", "Light tasks run on <b>spot</b> nodes."]);
+  });
+
+  it("says which project a plan adds to, and leads there", async () => {
+    const project = { id: "k3f7a2qz", title: "SSO for tenants", repository: P, issue: 412, url: `https://github.com/${P}/issues/412` };
+    const app = await page(broker([check(approval({ project }))]));
+    expect(app.querySelector("h1")?.textContent).toBe("Add to SSO for tenants");
+    expect([...app.querySelectorAll(".project-summary a")].map((a) => [text(a), a.getAttribute("href")])).toEqual([
+      ["Open the project", "/projects/k3f7a2qz"], ["acme/platform#412 ↗", `https://github.com/${P}/issues/412`]]);
+    expect(app.querySelector(".plan-umbrella")).toBeNull();
+  });
+
+  it("says when there is no such plan, and when it is not a project's", async () => {
+    for (const [name, answer, want] of [
+      ["an old plan", no(404, "handoff_expired", "handoff_expired: start a new handoff"), "No such plan"],
+      ["one of a single task", check(undefined, { approval: undefined }), "This plan makes no project"],
+    ] as const) {
+      const app = await page(broker([answer]));
+      expect(app.querySelector(".empty-state h2")?.textContent, name).toBe(want);
+      expect(app.querySelector(".plan"), name).toBeNull();
+    }
+  });
+
+  it("asks for the link to GitHub when there is no reading the plan without it", async () => {
+    const app = await page(broker([no(403, "not_linked", "your account is not linked to GitHub, so the broker cannot tell what you may write; link it first")]));
+    expect([...app.querySelector(".empty-state")!.children].map(text)).toEqual(["Link your GitHub account", "Maku reads there what you may start. Then open this page again.", "Link your GitHub account"]);
+    expect(app.querySelector(".empty-state a")?.getAttribute("href")).toBe("/link/github");
+  });
+
+  it("says in its own words what the broker tells a coding agent", async () => {
+    for (const [error, rest, want] of [
+      ["project_paused", "someone paused this project: resume it on its page, then try again", "The project is paused. Resume it first."],
+      ["project_read_only", "you can see this project but cannot add to it: you need write access to acme/platform", "you can see this project but cannot add to it: you need write access to acme/platform"],
+    ]) {
+      const app = await page(broker([no(409, error, `${error}: ${rest}`)]));
+      expect(app.querySelector(".fetch-error .notice")?.textContent, error).toBe(want);
+    }
+  });
+
+  it("shows why a plan is refused, with a way to ask again", async () => {
+    const app = await page(broker([no(403, "no_write", "issue 3: you cannot write to acme/web"), new Error("offline"), check()]));
+    expect(app.querySelector(".fetch-error .notice")?.textContent).toBe("issue 3: you cannot write to acme/web");
+    const retry = () => app.querySelector<HTMLButtonElement>('button[data-act="retry"]')!.click();
+    retry();
+    await vi.waitFor(() => expect(app.querySelector(".fetch-error .notice")?.textContent).toBe("This plan is unavailable: offline."));
+    retry();
+    await vi.waitFor(() => expect(row(app, 1)).not.toBeNull());
+  });
+});
````

- [ ] **Step 2: See it fail**

```bash
cd web && npx vitest run test/plan-page.test.ts
```

Expected: `Failed to resolve import "../src/plan-page" from "test/plan-page.test.ts". Does the file exist?`

- [ ] **Step 3: Share the pieces of the project's page**

Nothing changes in them. A plan's page uses them as they are, so a person recognises the page after the press.

````diff
--- a/web/src/newtask.ts
+++ b/web/src/newtask.ts
@@ -262,7 +262,7 @@ function startRefusalCopy(why?: string): string {
   }
 }
 
-async function readRefusal(r: Response): Promise<RefusalBody> {
+export async function readRefusal(r: Response): Promise<RefusalBody> {
   try {
     return (await r.json()) as RefusalBody;
   } catch {
--- a/web/src/projects.ts
+++ b/web/src/projects.ts
@@ -236,14 +236,14 @@ function footerWords(v: ProjectView): string {
 }
 
 // repoIn is a repository's name for someone reading about home: without the owner when they share it.
-function repoIn(home: string, repository: string): string {
+export function repoIn(home: string, repository: string): string {
   const [owner, name] = repository.split("/");
   return owner.toLowerCase() === home.split("/")[0].toLowerCase() ? name : repository;
 }
 
 const keyOf = (m: ProjectMember): string => `${m.repository}#${m.issue}`;
 // dotted joins facts on one line; the dot stays with the fact before it, so no line starts with one.
-const dotted = (...facts: (string | false)[]): string => facts.filter(Boolean).join("\u00a0· ");
+export const dotted = (...facts: (string | false)[]): string => facts.filter(Boolean).join("\u00a0· ");
 
 const nameOf = (m: ProjectMember, home: string): string => `${repoIn(home, m.repository)}#${m.issue}`;
 const issueLink = (m: ProjectMember, home: string): Node => outLink(nameOf(m, home), m.url, "project-ref");
@@ -305,7 +305,7 @@ function finishedPart(members: ProjectMember[], home: string): HTMLElement[] {
 }
 
 // markOf is what stands on the steps' line, for the eye alone: the words beside it say the same.
-function markOf(sign: Node | string): HTMLElement {
+export function markOf(sign: Node | string): HTMLElement {
   const mark = el("span", { className: "project-mark" });
   mark.setAttribute("aria-hidden", "true");
   mark.append(sign);
@@ -322,7 +322,7 @@ function withRuns(words: string, r: ProjectRelease, home: string): (Node | strin
 }
 
 // releaseItem is a release on the steps' line, in one sentence.
-function releaseItem(r: ProjectRelease, step: number, home: string): HTMLLIElement {
+export function releaseItem(r: ProjectRelease, step: number, home: string): HTMLLIElement {
   const li = el("li", { className: "project-step project-release" });
   li.dataset.keep = `release ${r.repository} ${step}`;
   li.dataset.state = r.state;
````

- [ ] **Step 4: Draw the plan**

An issue is one line, which opens on what it waits for and its whole text. Two things need care:

- A refusal that begins with its own code, such as `project_paused: …`, is written for a coding agent. The page says it in its own words, or without the code.
- A plan can have no `approval`. It then goes into no project, and starts where it was made.

````diff
--- a/web/src/intros.ts
+++ b/web/src/intros.ts
@@ -9,6 +9,7 @@ export interface Intro { text: string; docs: string }
 export const INTROS = {
   rooms: { text: "Each room is one task: what the agent does, what it cost, and what it needs from you.", docs: `${DOCS}use/interfaces/web-ui/` },
   projects: { text: "A project follows one umbrella issue and the tasks under it.", docs: `${DOCS}use/repositories/projects/` },
+  plan: { text: "Read the plan, then start it. To change an issue's text, ask your coding agent.", docs: `${DOCS}use/workflow/plans-and-splits/` },
   policies: { text: "A policy says which pull requests Maku may merge on its own, and which wait for you.", docs: `${DOCS}use/automation/policies-pages/` },
   approvalMemory: { text: "A rule lets Maku merge a change like one you already approved.", docs: `${DOCS}use/automation/policies-pages/` },
   repository: { text: "How this repository's pull requests are merged, and what Maku decided lately.", docs: `${DOCS}use/automation/policies-pages/` },
--- a/web/src/main.ts
+++ b/web/src/main.ts
@@ -5,6 +5,7 @@ import { fetchRoomctl } from "./dashboards";
 import { mountInstallBanner } from "./install-banner";
 import { mountProject, mountProjects, projectRoute } from "./projects";
 import { openRoom } from "./open-room";
+import { mountPlan, planRoute } from "./plan-page";
 import { mountRoom } from "./room";
 import { isRoutines, mountRoutines } from "./routines";
 import { canonicalPath, isSettings, learningHref, mountSettings, settingsFrame } from "./settings";
@@ -28,6 +29,7 @@ if (redirected) {
 
 const m = pathname.match(/^\/r\/([a-z2-7]{8})$/);
 const project = projectRoute(pathname);
+const plan = planRoute(pathname);
 // The install's unsafe settings, on the rooms list and every section page (the room has its own
 // per-run "Not sandboxed" banner).
 if (!m) void mountInstallBanner(app, fetch);
@@ -46,4 +48,5 @@ else if (pathname === "/learning") location.replace(learningHref(location.search
 else if (isRoutines(pathname)) void mountRoutines(app, pathname, fetch, theme, location.search);
 else if (isSettings(pathname)) void mountSettings(app, pathname, fetch, theme);
 else if (project) void (project.id === undefined ? mountProjects(app, fetch, theme) : mountProject(app, project.id, fetch, theme));
+else if (plan) void mountPlan(app, plan, fetch, theme);
 else void listRooms(app, fetch, {}, theme);
new file mode 100644
--- /dev/null
+++ b/web/src/plan-page.ts
@@ -0,0 +1,159 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// One page to approve a plan (/plans/{id}): its project's page before the project runs. The steps, their order, the
+// amounts and the words are the broker's: the page adds nothing up. Titles and texts are somebody's words, set as text,
+// never as markup.
+
+import { api, SignInRequired } from "./api";
+import { el } from "./controls";
+import { usd } from "./format";
+import { icon } from "./icons";
+import { INTROS } from "./intros";
+import { outLink } from "./links";
+import { readRefusal } from "./newtask";
+import { dotted, markOf, releaseItem, repoIn, type ProjectRelease } from "./projects";
+import { REFUSALS } from "./refusals";
+import { mountShell, tabTitle } from "./shell";
+import { emptyState, loadingSkeleton, renderFetchError } from "./states";
+import type { ThemeController } from "./theme";
+
+// An issue of the plan: index is its place there, which names it until it is filed, and microUSD the most it may
+// cost on its workflow. outcome is there when it does not ask for a change. waits says what has to happen first.
+export interface PlanIssue {
+  index: number; repository: string; title: string; workflow: string; microUSD: number;
+  outcome?: string; waits?: string; filed?: { issue: number; url: string };
+}
+
+export interface PlanStep { number: number; releases?: ProjectRelease[]; issues: PlanIssue[] }
+
+// A repository the plan files in. Where the viewer may not start tasks, its issues are filed and wait. workflows are
+// those the viewer may give an issue there, the repository's default first; without them it is a maintainer's choice.
+export interface PlanRepository {
+  repository: string; canStart: boolean; canStartWhy?: string; starters?: string[];
+  workflows?: { name: string; description?: string; microUSD: number }[];
+}
+
+// What the page is drawn from. project has an id when it exists already, and a body when the plan makes it. does says
+// what Start does, a sentence each, and label is the button's words: without them there is nothing to press.
+export interface PlanApproval {
+  project: { id?: string; title: string; body?: string; repository: string; issue?: number; url?: string };
+  steps: PlanStep[]; repositories: PlanRepository[]; issues: number; microUSD: number;
+  does?: string[]; label?: string; started?: boolean;
+}
+
+// POST /api/handoffs/{id}/check?projects=1 (docs/reference/api.md). issues have the texts, and filed says which of the
+// filed ones a Start is still to start. A plan that files into no project has no approval.
+export interface PlanCheck {
+  id: string; hash: string; canStart?: boolean; canStartWhy?: string;
+  issues?: { index: number; body: string }[]; filed?: { index: number; toStart?: boolean }[]; approval?: PlanApproval;
+}
+
+// planRoute reads a plan's page out of a path: its id, or "" for any other path.
+export const planRoute = (pathname: string): string => pathname.match(/^\/plans\/([^/]+)$/)?.[1] ?? "";
+
+// A plan in a project is read and changed in one place. projects=1 says that this page can show it.
+const CHECK = "check?projects=1";
+
+// issueItem is one issue: a line that opens on what it waits for and its text.
+function issueItem(is: PlanIssue, v: PlanCheck, a: PlanApproval): HTMLLIElement {
+  const name = repoIn(a.project.repository, is.repository) + (is.filed ? `#${is.filed.issue}` : "");
+  const line = el("summary");
+  line.append(el("span", { className: "project-ref", textContent: name }), el("span", { className: "project-title", textContent: is.title }),
+    el("span", { className: "plan-cost", textContent: dotted(is.workflow, is.outcome?.replace("-", " ") ?? "", usd(is.microUSD)) }));
+  const open = el("div", { className: "plan-open" });
+  if (is.waits) {
+    const waits = el("p", { className: "plan-waits" });
+    waits.append(icon("hourglass"), el("span", { textContent: is.waits }));
+    open.append(waits);
+  }
+  if (is.filed) open.append(onGitHub(name, is.filed.url));
+  open.append(el("pre", { className: "new-task-body", textContent: v.issues?.find((i) => i.index === is.index)?.body ?? "" }));
+  const fold = el("details");
+  fold.append(line, open);
+  const li = el("li", { className: "plan-issue" });
+  li.dataset.keep = `issue ${is.index}`;
+  li.append(fold);
+  return li;
+}
+
+function onGitHub(name: string, url: string): HTMLElement {
+  const p = el("p");
+  p.append(outLink(`Open ${name} on GitHub`, url));
+  return p;
+}
+
+// projectPart is the project that the issues go into: the one they are added to, or the umbrella issue that makes it.
+function projectPart(p: PlanApproval["project"]): HTMLElement {
+  if (p.id) {
+    const line = el("p", { className: "project-summary" });
+    line.append(el("a", { href: `/projects/${encodeURIComponent(p.id)}`, textContent: "Open the project" }), outLink(`${p.repository}#${p.issue}`, p.url ?? ""));
+    return line;
+  }
+  const umbrella = el("details", { className: "plan-umbrella" });
+  umbrella.append(el("summary", { textContent: `The umbrella issue, in ${p.repository}` }));
+  if (p.issue) umbrella.append(onGitHub(`${repoIn(p.repository, p.repository)}#${p.issue}`, p.url ?? ""));
+  umbrella.append(el("pre", { className: "new-task-body", textContent: p.body ?? "" }));
+  return umbrella;
+}
+
+// planBody is the page: the project, then the steps as the project's page shows them.
+function planBody(v: PlanCheck, a: PlanApproval): Node[] {
+  const home = a.project.repository;
+  const issues = a.steps.flatMap((s) => s.issues);
+  const steps = el("ol", { className: "rooms project-steps" });
+  steps.append(...a.steps.flatMap((s) => {
+    const li = el("li", { className: "project-step" });
+    const list = el("ul", { className: "plan-issues" });
+    list.append(...s.issues.map((is) => issueItem(is, v, a)));
+    li.append(markOf(String(s.number)), el("h2", { className: "project-step-name", textContent: `Step ${s.number}` }), list);
+    return [...(s.releases ?? []).map((r) => releaseItem(r, s.number, home)), li];
+  }));
+  // One width for the repositories' names, the longest one's, so that the titles line up from step to step.
+  const names = issues.map((is) => repoIn(home, is.repository).length + (is.filed ? `#${is.filed.issue}`.length : 0));
+  steps.style.setProperty("--plan-ref", `${Math.min(Math.max(...names), 24)}ch`);
+  return [projectPart(a.project), steps];
+}
+
+// mountPlan renders /plans/{id}.
+export async function mountPlan(app: HTMLElement, id: string, get: typeof fetch = fetch, theme?: ThemeController): Promise<void> {
+  const shell = mountShell(app, { section: "projects", title: "Plan", crumbs: [{ label: "Projects", href: "/projects" }, { label: "Plan" }], intro: INTROS.plan, get, theme });
+  shell.main.append(loadingSkeleton("Loading the plan"));
+
+  // send asks the broker about the plan: is holds its answer, and without one error and message say why, in its words
+  // when it has some. Neither is there once the session ended: the page's own line says that.
+  const send = async <T>(act: string, body: object, otherwise: (why: string) => string): Promise<{ is?: T; error?: string; message?: string }> => {
+    try {
+      const r = await api(`/api/handoffs/${encodeURIComponent(id)}/${act}`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) }, get);
+      if (r.ok) return { is: (await r.json()) as T };
+      const { error = "failed", message = "" } = await readRefusal(r);
+      // One that begins with its code is written for a coding agent.
+      const own = message.startsWith(`${error}: `) ? REFUSALS[error] ?? message.slice(error.length + 2) : message;
+      return { error, message: own || otherwise(`HTTP ${r.status}`) };
+    } catch (e) {
+      return e instanceof SignInRequired ? {} : { error: "lost", message: otherwise(e instanceof Error ? e.message : String(e)) };
+    }
+  };
+  // instead is the page when there is no plan to show: it is gone, or the viewer's account is not linked.
+  let gone = false;
+  const instead = (error?: string): boolean => {
+    const page = error === "handoff_expired" ? emptyState({ title: "No such plan", action: el("a", { href: "/projects", textContent: "All projects" }),
+      body: "A plan is for the person who asked for it, and is kept for 24 hours. Ask your coding agent to hand it off again." })
+      : error === "not_linked" ? emptyState({ title: "Link your GitHub account", action: el("a", { href: "/link/github", textContent: "Link your GitHub account" }),
+        body: "Maku reads there what you may start. Then open this page again." }) : undefined;
+    if (page) {
+      gone = true;
+      shell.main.replaceChildren(page);
+    }
+    return !!page;
+  };
+  const first = await send<PlanCheck>(CHECK, {}, (why) => `This plan is unavailable: ${why}.`);
+  if (instead(first.error)) return;
+  if (!first.is) return shell.main.replaceChildren(renderFetchError(first.message ?? "Signed out.", () => void mountPlan(app, id, get, theme)));
+  const v = first.is, a = v.approval;
+  if (!a) {
+    return shell.main.replaceChildren(emptyState({ title: "This plan makes no project", action: el("a", { href: "/?new=1", textContent: "New task" }),
+      body: "Start it where it was made: in New task, or from your coding agent." }));
+  }
+  const title = a.project.id ? `Add to ${a.project.title}` : a.project.title;
+  document.title = tabTitle(title);
+  shell.header.querySelector("h1")!.textContent = title;
+  const body = el("div", { className: "project plan" });
+  body.append(...planBody(v, a));
+  shell.main.replaceChildren(body);
+}
````

- [ ] **Step 5: Style it, and write the rule down**

````diff
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -467,6 +467,13 @@ steps, then what is not started.
   word on a card that the heading says.
 - The order and every word come from the broker: the page sorts nothing and explains nothing of its own.
 
+### Plan page
+A project before it runs (`/plans/{id}`, `plan-page.ts`): its page's steps, marks and releases, with nothing on
+GitHub yet.
+- **An issue is one line** of its step (`issueItem`): the repository, the title, then the workflow and the most it
+  may cost. It opens on what the issue waits for and on its whole text, so 20 issues stay readable. The repositories'
+  names have one width (`--plan-ref`), and the titles line up from step to step.
+
 ### Options
 An **Options** button opens a panel (`disclosure.ts`) for what is set once or rarely; its accessible name
 lists what is inside. "More" is the bottom bar's word alone. It is no ARIA menu: it
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -1507,6 +1507,35 @@ table.rooms { width: calc(100% - 32px); margin: 0 16px; border-collapse: collaps
   .project-table td:empty { display: none; }
   .project-table td[data-label]::before { content: attr(data-label) " "; color: var(--muted-foreground); font-size: var(--text-small); }
 }
+/* A plan's page (plan-page.ts): the project's page before it runs. An issue is one line of its step, which opens on
+   its text. */
+.plan { max-width: 64rem; box-sizing: border-box; }
+.plan-umbrella { margin: 0 16px; }
+.plan-umbrella > p { margin: 0 0 8px; }
+.plan-issues { list-style: none; margin: 0; padding: 0; border: 1px solid var(--border); border-radius: var(--radius-md); background: var(--card); }
+.plan-issue + .plan-issue { border-top: 1px solid var(--border); }
+/* The repositories' names have one width, in the letters of their font: the summary's own. */
+.plan-issue summary {
+  display: grid; grid-template-columns: auto var(--plan-ref) minmax(0, 1fr) auto; gap: 0 12px; align-items: baseline; padding-inline: 16px;
+  font: 500 var(--text-small)/var(--leading-small) var(--font-mono);
+}
+.plan-issue summary::before { margin: 0; translate: 0 -3px; }
+.plan-issue .project-ref { color: var(--muted-foreground); }
+.plan-issue .project-title { font: 700 var(--text-body)/var(--leading-body) var(--font-sans); }
+.plan-cost { color: var(--muted-foreground); font: 400 var(--text-small)/var(--leading-small) var(--font-sans); font-variant-numeric: tabular-nums; }
+.plan-open { display: grid; gap: 12px; padding: 4px 16px 16px 33px; }
+.plan-open :is(p, pre) { margin: 0; }
+:is(.plan-open, .plan-umbrella) > pre { max-height: none; } /* what is approved is read whole */
+.plan-waits { display: flex; gap: 8px; color: var(--muted-foreground); font-size: var(--text-small); line-height: var(--leading-small); overflow-wrap: anywhere; }
+.plan-waits .icon { margin-top: 3px; }
+@media (max-width: 640px) {
+  /* A phone puts a title under its repository and its cost, and the cost under the repository when the two do not fit. */
+  .plan-issue summary { position: relative; display: flex; flex-wrap: wrap; justify-content: space-between; gap: 0 12px; padding: 10px 16px 10px 33px; }
+  .plan-issue summary::before { position: absolute; left: 16px; top: 20px; translate: none; }
+  .plan-issue .project-title { order: 1; flex: 1 0 100%; line-height: 22px; }
+  .plan-cost { line-height: var(--leading-body); }
+  .plan-open { padding-left: 16px; }
+}
 
 /* Approval card: the plain-words block leads, the raw command folds under details. */
 .approval-intent { margin: 0; font-weight: 700; }
@@ -2356,7 +2385,6 @@ button.copy-command { min-height: 0; padding: 0 8px; font-size: var(--text-small
 /* The project a New task files into: one read-only line, and the control that drops it. */
 .new-task-project { margin: 0; display: flex; flex-wrap: wrap; gap: 6px; align-items: baseline; font-size: var(--text-small); }
 .new-task-project-name { font-weight: 700; }
-.new-task-filed-project { margin: 0; font-size: var(--text-small); }
 /* New task on a project's page: a link drawn as a plain button. The page's blue answer is what needs you. */
 .project-new-task { display: inline-flex; align-items: center; min-height: var(--hit); box-sizing: border-box; border: 1px solid var(--border); border-radius: var(--radius-control); padding: 0 12px; background: var(--card); color: var(--card-foreground); text-decoration: none; font-size: var(--text-small); font-weight: 500; }
 .project-new-task:hover { box-shadow: var(--shadow-border-hover); }
````

- [ ] **Step 6: See it pass, and build the bundle**

```bash
cd web && npx tsc --noEmit && npx vitest run test/plan-page.test.ts test/projects.test.ts test/shell.test.ts test/type-scale.test.ts && npm run build
```

- [ ] **Step 7: Commit**

```bash
git add web internal/humanapi/ui/dist
git commit -m "feat(web): show a plan as its project's page"
```

## Task 2: One press files the plan, links it and starts it

**Files:**
- Modify: `web/src/plan-page.ts`, `web/src/newtask.ts`, `web/src/api.ts`, `web/src/busy.ts`, `web/src/app.css`, `web/DESIGN.md`, `website/content/docs/use/workflow/plans-and-splits.md`
- Test: `web/test/plan-page.test.ts`, `web/test/newtask.test.ts`, `web/test/busy.test.ts`

**Interfaces:**
- Consumes `POST /api/handoffs/{id}/start` with `{"hash": "…"}`, from the first plan of phase 4:

  | Answer | What the page does |
  |---|---|
  | `201` with `more: true`, `text` and `issues[]` (`index`, `issue`, `url`) | Shows `text`, puts the numbers on the lines, and sends the same request again |
  | `201` without `more` | Goes to `/projects/{project.id}`, in place of this page |
  | `409 start_running` | Another press is filing it: waits three seconds and asks again, ten times at most |
  | `409 plan_changed` | Reads the plan again and shows it. Starts nothing by itself |
  | `404 handoff_expired`, `403 not_linked` | Shows that page in place of the plan |
  | Any other refusal | Shows `message`, reads the plan again, and gives the button back |

- Produces:
  - `nav.replace(url: string): void` in `web/src/api.ts`
  - `forgetTaskPlan(id: string): void` and `startRefusalCopy(why?: string): string` in `web/src/newtask.ts`

- [ ] **Step 1: Write the failing tests**

````diff
--- a/web/test/busy.test.ts
+++ b/web/test/busy.test.ts
@@ -1,4 +1,4 @@
-import { afterEach, describe, expect, it } from "vitest";
+import { afterEach, describe, expect, it, vi } from "vitest";
 import { busy } from "../src/busy";
 
 const make = () => {
@@ -23,6 +23,19 @@ describe("busy", () => {
     expect(b.firstChild).toBe(icon);
     expect(document.activeElement).toBe(b);
   });
+  it("gives the focus back without moving the page: the button may be pinned over what is read", async () => {
+    const b = make();
+    b.focus();
+    const focus = vi.spyOn(b, "focus");
+    // jsdom leaves the focus on a button that is disabled, where a browser drops it.
+    await busy(b, "Planning…", async () => {
+      const gone = document.createElement("input");
+      document.body.append(gone);
+      gone.focus();
+      gone.remove();
+    });
+    expect(focus.mock.calls).toEqual([[{ preventScroll: true }]]);
+  });
   it("puts the button back when the act fails, and hands its error on", async () => {
     const b = make();
     await expect(busy(b, "Planning…", async () => { throw new Error("no"); })).rejects.toThrow("no");
--- a/web/test/newtask.test.ts
+++ b/web/test/newtask.test.ts
@@ -1,7 +1,7 @@
 // SPDX-License-Identifier: Apache-2.0
 
 import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
-import { offerTaskRooms, draftKey, newTaskForm, offerServedRepositories, prefillTaskProject, restoreTaskPlan, setTaskProject } from "../src/newtask";
+import { offerTaskRooms, draftKey, forgetTaskPlan, newTaskForm, offerServedRepositories, prefillTaskProject, restoreTaskPlan, setTaskProject } from "../src/newtask";
 
 function jsonResp(body: unknown, status = 200): Response {
   return new Response(JSON.stringify(body), {
@@ -664,6 +664,15 @@ describe("New task into a project", () => {
       "https://github.com/acme/web/issues/43", "https://github.com/acme/platform/issues/412"]);
   });
 
+  it("drops a draft once its plan is started on the plan's page, and no other", () => {
+    const draft = JSON.stringify({ text: "fix the dead install link", plan: "h1" });
+    sessionStorage.setItem(draftKey, draft);
+    forgetTaskPlan("h2");
+    expect(sessionStorage.getItem(draftKey)).toBe(draft);
+    forgetTaskPlan("h1");
+    expect(sessionStorage.getItem(draftKey)).toBeNull();
+  });
+
   it("Remove drops the project, and the plan is sent without it", async () => {
     const calls: { url: string; body: Record<string, unknown> }[] = [];
     const get = broker(calls, checked(), { repository: "acme/web", issue: 42, url: "https://github.com/acme/web/issues/42" });
--- a/web/test/plan-page.test.ts
+++ b/web/test/plan-page.test.ts
@@ -1,6 +1,8 @@
 // SPDX-License-Identifier: Apache-2.0
 
-import { afterEach, describe, expect, it, vi } from "vitest";
+import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
+import { nav } from "../src/api";
+import { draftKey } from "../src/newtask";
 import { mountPlan, planRoute, type PlanApproval, type PlanCheck, type PlanIssue } from "../src/plan-page";
 
 const P = "acme/platform", W = "acme/web";
@@ -32,22 +34,24 @@ const check = (a: PlanApproval | undefined = approval(), over: Partial<PlanCheck
   issues: [1, 2, 3].map((index) => ({ index, body: `## Goal\nIssue ${index} says <b>why</b>.` })), ...over,
 });
 
-type Answer = PlanCheck | { status: number; body: unknown } | Error;
+type Answer = PlanCheck | { status: number; body: unknown } | Error | Promise<PlanCheck>;
 const no = (status: number, error: string, message = "") => ({ status, body: { error, message } });
+const filed = (body: unknown) => ({ status: 201, body });
 
-// broker answers the plan's check from a list, in order, and keeps what was asked.
-function broker(checks: Answer[]) {
+// broker answers the plan's two routes, each from its own list, in order, and keeps what was asked.
+function broker(checks: Answer[], starts: Answer[] = []) {
   const calls: { url: string; body: Record<string, unknown> }[] = [];
   const get = (async (input: RequestInfo | URL, init?: RequestInit) => {
     const url = String(input);
     if (!url.startsWith("/api/handoffs/")) return new Response("", { status: 404 });
     calls.push({ url, body: JSON.parse(String(init?.body)) as Record<string, unknown> });
-    const next = checks.shift();
+    const next = await (url.endsWith("/start") ? starts : checks).shift();
     if (!next) throw new Error(`no answer left for ${url}`);
     if (next instanceof Error) throw next;
     return "status" in next ? new Response(JSON.stringify(next.body), { status: next.status }) : new Response(JSON.stringify(next));
   }) as typeof fetch;
-  return { get, calls };
+  const asked = (act: string) => calls.filter((c) => c.url.includes(`/${act}`)).map((c) => c.body);
+  return { get, calls, asked };
 }
 
 async function page(b: ReturnType<typeof broker>): Promise<HTMLElement> {
@@ -58,8 +62,23 @@ async function page(b: ReturnType<typeof broker>): Promise<HTMLElement> {
 }
 const text = (e: Element | null | undefined) => e?.textContent?.replace(/\s+/g, " ").trim() ?? "";
 const row = (app: HTMLElement, n: number) => app.querySelector<HTMLElement>(`.plan-issue[data-keep="issue ${n}"]`)!;
+const cost = (app: HTMLElement, n: number) => text(row(app, n).querySelector(".plan-cost"));
+const startButton = (app: HTMLElement) => app.querySelector<HTMLButtonElement>('button[data-act="start-plan"]');
+const said = (app: HTMLElement) => text(app.querySelector(".plan-said"));
+const does = (app: HTMLElement) => [...app.querySelectorAll(".plan-does > *")].map(text);
+const refs = (app: HTMLElement) => [1, 2, 3].map((n) => text(row(app, n).querySelector(".project-ref")));
 
-afterEach(() => document.body.replaceChildren());
+let went: string[];
+beforeEach(() => {
+  went = [];
+  vi.spyOn(nav, "replace").mockImplementation((url) => { went.push(url); });
+});
+afterEach(() => {
+  vi.restoreAllMocks();
+  vi.useRealTimers();
+  sessionStorage.clear();
+  document.body.replaceChildren();
+});
 
 describe("planRoute", () => {
   it("reads a plan's id out of its path alone", () => {
@@ -83,6 +102,9 @@ describe("a plan's page", () => {
       ["web", "<i>factory</i>: light tasks", "standard · $5.10"],
     ]);
     expect(app.querySelector("main b, main i")).toBeNull();
+    expect(does(app)).toEqual([DOES]);
+    expect(startButton(app)?.textContent).toBe("Start 3 issues, up to $15.30");
+    expect(startButton(app)?.getAttribute("aria-describedby")).toBe(app.querySelector(".plan-does")!.id);
   });
 
   it("opens an issue on what it waits for and its text, and the umbrella issue on its own", async () => {
@@ -96,12 +118,40 @@ describe("a plan's page", () => {
   });
 
   it("says which project a plan adds to, and leads there", async () => {
+    const line = "Maku files 3 issues in 2 repositories under this project, links them in this order, adds $15.30 to the project's amount, and starts each one when its turn comes.";
     const project = { id: "k3f7a2qz", title: "SSO for tenants", repository: P, issue: 412, url: `https://github.com/${P}/issues/412` };
-    const app = await page(broker([check(approval({ project }))]));
+    const app = await page(broker([check(approval({ project, does: [line] }))]));
     expect(app.querySelector("h1")?.textContent).toBe("Add to SSO for tenants");
     expect([...app.querySelectorAll(".project-summary a")].map((a) => [text(a), a.getAttribute("href")])).toEqual([
       ["Open the project", "/projects/k3f7a2qz"], ["acme/platform#412 ↗", `https://github.com/${P}/issues/412`]]);
     expect(app.querySelector(".plan-umbrella")).toBeNull();
+    expect(does(app)).toEqual([line]);
+  });
+
+  it("names whoever may start the issues that this Start leaves", async () => {
+    const others = "You can't start tasks in web: its issue waits until @sam or @kim starts it from the project's page.";
+    const app = await page(broker([check(approval({
+      repositories: [{ repository: P, canStart: true, workflows: WORKFLOWS }, { repository: W, canStart: false, canStartWhy: "not_maintainer", starters: ["sam", "kim"] }],
+      issues: 2, microUSD: 10_200_000, does: [DOES, others], label: "Start 2 issues, up to $10.20",
+    }))]));
+    expect([1, 2, 3].map((n) => cost(app, n))).toEqual(["standard · $5.10", "standard · $5.10", "standard · not in this Start"]);
+    expect(does(app)).toEqual([DOES, others]);
+  });
+
+  it("has no Start when there is nothing to press, and says why", async () => {
+    const ask = "You can't start tasks in platform: ask @ann.";
+    for (const [name, over, want] of [
+      ["someone else's to start", { canStart: false, canStartWhy: "not_maintainer" }, [ask]],
+      ["no start from here", { canStart: false, canStartWhy: "repository_not_offered" }, [ask, "Starting tasks from here is not offered on this repository."]],
+      ["nothing left to start", { canStart: true }, [ask]],
+    ] as const) {
+      const a = approval({ label: undefined, issues: 0, microUSD: 0, does: [ask],
+        repositories: [P, W].map((repository) => ({ repository, canStart: false, canStartWhy: "not_maintainer", starters: ["ann"] })) });
+      const app = await page(broker([check(a, over)]));
+      expect(startButton(app), name).toBeNull();
+      expect(does(app), name).toEqual(want);
+      expect(cost(app, 1), name).toBe("standard · $5.10"); // what it would cost
+    }
   });
 
   it("says when there is no such plan, and when it is not a project's", async () => {
@@ -111,7 +161,7 @@ describe("a plan's page", () => {
     ] as const) {
       const app = await page(broker([answer]));
       expect(app.querySelector(".empty-state h2")?.textContent, name).toBe(want);
-      expect(app.querySelector(".plan"), name).toBeNull();
+      expect(app.querySelector(".plan, .plan-start"), name).toBeNull();
     }
   });
 
@@ -141,3 +191,140 @@ describe("a plan's page", () => {
     await vi.waitFor(() => expect(row(app, 1)).not.toBeNull());
   });
 });
+
+describe("one press", () => {
+  const more = (n: number, issues: unknown[]) => filed({ more: true, text: `${n} of 4 filed`, project: { id: "", ...filedAs(1230) }, issues });
+  const one = { index: 1, ...filedAs(1231) }, two = { index: 2, ...filedAs(1232) }, three = { index: 3, ...filedAs(77, W) };
+  const all = filed({ project: { id: "n3w2pr7j", ...filedAs(1230) }, issues: [one, two, three] });
+  const cut = (...issues: { index: number; issue: number; url: string }[]) => check(
+    approval({ project: { ...approval().project, ...filedAs(1230) }, does: [`${issues.length + 1} of 4 are filed already. Start files the rest, links them in this order, and starts each one when its turn comes.`] },
+      Object.fromEntries(issues.map((i) => [i.index, { filed: { issue: i.issue, url: i.url } }]))),
+    { filed: issues.map((i) => ({ ...i, toStart: true })) });
+  const press = (app: HTMLElement) => startButton(app)!.click();
+
+  it("files the plan in as many requests as it takes, and ends on the project's page", async () => {
+    let last!: (c: PlanCheck) => void;
+    const b = broker([check()], [more(1, []), more(3, [one, two]), new Promise<PlanCheck>((done) => { last = done; })]);
+    const app = await page(b);
+    sessionStorage.setItem(draftKey, JSON.stringify({ text: "runs on spot nodes", plan: "h1" }));
+    press(app);
+    expect([startButton(app)!.textContent, startButton(app)!.disabled]).toEqual(["Starting…", true]);
+    await vi.waitFor(() => expect(said(app)).toBe("3 of 4 filed"));
+    expect(does(app)).toEqual([]);
+    expect(refs(app)).toEqual(["platform#1231", "platform#1232", "web"]);
+    expect(went).toEqual([]);
+    last(all.body as PlanCheck);
+    await vi.waitFor(() => expect(went).toEqual(["/projects/n3w2pr7j"]));
+    expect(b.asked("start")).toEqual([{ hash: "sha256:1" }, { hash: "sha256:1" }, { hash: "sha256:1" }]);
+    expect(sessionStorage.getItem(draftKey)).toBeNull(); // New task does not offer it a second time
+    expect(startButton(app)!.disabled).toBe(true);
+  });
+
+  it("ends on the list of projects when the answer names none", async () => {
+    const app = await page(broker([check()], [filed({ project: { id: "" }, issues: [] })]));
+    press(app);
+    await vi.waitFor(() => expect(went).toEqual(["/projects"]));
+  });
+
+  it("says what is filed when GitHub stops it, numbers those rows, and the next press files the rest", async () => {
+    const message = "2 of 3 issues are filed: #1231 and web#77. GitHub did not take the next one. Start again to file the rest.";
+    const b = broker([check(), cut(one, three)], [no(503, "start_failed", message), all]);
+    const app = await page(b);
+    expect(refs(app)).toEqual(["platform", "platform", "web"]);
+    startButton(app)!.focus();
+    press(app);
+    await vi.waitFor(() => expect(said(app)).toBe(message));
+    expect(refs(app)).toEqual(["platform#1231", "platform", "web#77"]); // the issues of the sentence, in either repository
+    expect(app.querySelector<HTMLElement>(".plan-said")!.dataset.tone).toBe("bad");
+    expect(does(app)).toEqual([]); // the sentence above says it
+    expect([startButton(app)!.textContent, startButton(app)!.disabled]).toEqual(["Start 3 issues, up to $15.30", false]);
+    expect(document.activeElement).toBe(startButton(app));
+    press(app);
+    expect(said(app)).toBe("");
+    await vi.waitFor(() => expect(went).toEqual(["/projects/n3w2pr7j"]));
+  });
+
+  it("waits for another press of the same plan, then goes on by itself", async () => {
+    vi.useFakeTimers();
+    const message = "This plan is already being started. Open it again in a moment.";
+    const b = broker([check()], [no(409, "start_running", message), all]);
+    const app = await page(b);
+    press(app);
+    await vi.advanceTimersByTimeAsync(2_900);
+    expect([said(app), b.asked("start").length, startButton(app)!.disabled]).toEqual(["This plan is already being started, maybe in another tab.", 1, true]);
+    await vi.advanceTimersByTimeAsync(200);
+    expect(went).toEqual(["/projects/n3w2pr7j"]);
+  });
+
+  it("gives the button back when the other press never ends", async () => {
+    vi.useFakeTimers();
+    const message = "This plan is already being started. Open it again in a moment.";
+    const app = await page(broker([check(), check()], Array.from({ length: 30 }, () => no(409, "start_running", message))));
+    press(app);
+    await vi.advanceTimersByTimeAsync(60_000);
+    expect([said(app), startButton(app)!.disabled]).toEqual([message, false]);
+  });
+
+  it("starts nothing when the plan changed since it was read, and shows the new one", async () => {
+    const dearer = check(approval({ label: "Start 3 issues, up to $18.00", microUSD: 18_000_000 }), { hash: "sha256:9" });
+    const b = broker([check(), dearer], [no(409, "plan_changed", "the plan was superseded; the newer one is the one to confirm"), all]);
+    const app = await page(b);
+    press(app);
+    await vi.waitFor(() => expect(said(app)).toBe("The plan changed since you read it. Read it again, then start it."));
+    expect(startButton(app)!.textContent).toBe("Start 3 issues, up to $18.00");
+    expect(does(app)).toEqual([DOES]);
+    expect([b.asked("start").length, went]).toEqual([1, []]);
+    press(app);
+    await vi.waitFor(() => expect(went).toHaveLength(1));
+    expect(b.asked("start").at(-1)).toEqual({ hash: "sha256:9" });
+  });
+
+  it("says why nothing is started, and not that Start would do it", async () => {
+    const message = "Every issue is filed and linked, and nothing is started: web#77 was changed on GitHub after it was filed, so it is not what you approved. Read it there, then start the project from its page.";
+    const b = broker([check(), cut(one, two, three)], [no(409, "edited_issue", message)]);
+    const app = await page(b);
+    press(app);
+    await vi.waitFor(() => expect(said(app)).toBe(message));
+    expect([does(app), refs(app)]).toEqual([[], ["platform#1231", "platform#1232", "web#77"]]);
+  });
+
+  it("has no plan to show any more once it is gone, or the account is unlinked", async () => {
+    for (const [refused, want] of [[no(404, "handoff_expired", "handoff_expired: start a new handoff"), "No such plan"],
+      [no(403, "not_linked", "Link your GitHub account before starting a task."), "Link your GitHub account"]] as const) {
+      const app = await page(broker([check()], [refused]));
+      startButton(app)!.click();
+      await vi.waitFor(() => expect(app.querySelector(".empty-state h2")?.textContent).toBe(want));
+      expect(app.querySelector(".plan, .plan-start"), want).toBeNull();
+    }
+  });
+
+  it("says that a lost connection loses nothing", async () => {
+    const app = await page(broker([check(), new Error("offline")], [new Error("offline")]));
+    press(app);
+    await vi.waitFor(() => expect(said(app)).toBe("Start did not finish: offline. Start again: nothing is filed twice."));
+    expect(startButton(app)!.disabled).toBe(false);
+  });
+
+  it("opens again where it stopped", async () => {
+    const app = await page(broker([cut(one)]));
+    expect(text(row(app, 1).querySelector(".project-ref"))).toBe("platform#1231");
+    expect([...row(app, 1).querySelectorAll("a")].map((a) => [text(a), a.getAttribute("href")])).toEqual([["Open platform#1231 on GitHub ↗", one.url]]);
+    expect(text(app.querySelector(".plan-umbrella a"))).toBe("Open platform#1230 on GitHub ↗");
+    expect(does(app)).toEqual(["2 of 4 are filed already. Start files the rest, links them in this order, and starts each one when its turn comes."]);
+    expect(startButton(app)).not.toBeNull();
+  });
+
+  it("leaves one that somebody filed by hand out of this Start", async () => {
+    const byHand = cut(one);
+    byHand.filed = [{ ...one, toStart: false }];
+    const app = await page(broker([byHand]));
+    expect([1, 2].map((n) => cost(app, n))).toEqual(["standard · not in this Start", "standard · $5.10"]);
+  });
+
+  it("goes to the project's page when the plan is started already", async () => {
+    const started = check(approval({ started: true, label: undefined, project: { id: "n3w2pr7j", title: "Spot", repository: P } }));
+    const app = await page(broker([started]));
+    expect(went).toEqual(["/projects/n3w2pr7j"]);
+    expect(app.querySelector(".plan")).toBeNull(); // nothing flashes on the way
+  });
+});
````

- [ ] **Step 2: See them fail**

```bash
cd web && npx vitest run test/plan-page.test.ts test/newtask.test.ts test/busy.test.ts
```

Expected: 24 tests fail. In `plan-page.test.ts` all of them do, with `The property "replace" is not defined on the object`: the tests replace `nav.replace`, which is not there yet. The two others say `forgetTaskPlan is not a function` and `expected [ [] ] to deeply equal [ [ { preventScroll: true } ] ]`.

- [ ] **Step 3: What the press needs elsewhere**

- **`nav.replace`**: Back must not lead to a plan that is started. That page would only send you forward again.
- **`busy`** gives the focus back without a scroll: the button is pinned over what you read.
- **`forgetTaskPlan`** drops the draft that New task keeps, once its plan is started.

````diff
--- a/web/src/api.ts
+++ b/web/src/api.ts
@@ -3,8 +3,8 @@
 import type { RoomEvent } from "./conn";
 import type { WaitsFor } from "./run-status";
 
-// Where the page goes; an object so tests can replace it (jsdom does not navigate).
-export const nav = { go: (url: string) => location.assign(url) };
+// Where the page goes; an object so tests can replace it (jsdom does not navigate). replace leaves no way Back.
+export const nav = { go: (url: string) => location.assign(url), replace: (url: string) => location.replace(url) };
 
 export class SignInRequired extends Error {
   constructor() { super("Signed out."); }
--- a/web/src/busy.ts
+++ b/web/src/busy.ts
@@ -18,7 +18,7 @@ export async function busy<T>(b: HTMLButtonElement, label: string, fn: () => Pro
     b.removeAttribute("aria-busy");
     b.replaceChildren(...was.children);
     // A browser drops the focus from a button it disables: give it back, unless the reader moved on.
-    if (was.focused && b.isConnected && (document.activeElement === document.body || !document.activeElement)) b.focus();
+    if (was.focused && b.isConnected && (document.activeElement === document.body || !document.activeElement)) b.focus({ preventScroll: true });
   }
 }
 
--- a/web/src/newtask.ts
+++ b/web/src/newtask.ts
@@ -246,7 +246,7 @@ function linkGitHubNotice(): HTMLElement {
   return p;
 }
 
-function startRefusalCopy(why?: string): string {
+export function startRefusalCopy(why?: string): string {
   switch (why) {
     case "no_write":
       return "You do not have write access to this repository on GitHub.";
@@ -366,6 +366,11 @@ function readDraft(store: Storage | undefined): TaskDraft | undefined {
   } catch { return undefined; }
 }
 
+// forgetTaskPlan drops the kept draft whose plan was started on the plan's own page.
+export function forgetTaskPlan(id: string): void {
+  try { if (readDraft(sessionStorage)?.plan === id) sessionStorage.removeItem(draftKey); } catch { /* storage refused */ }
+}
+
 export function newTaskForm(get: typeof fetch = fetch, repos: string[] = [],
   store: Storage | undefined = typeof sessionStorage === "undefined" ? undefined : sessionStorage): HTMLElement {
   const root = el("section", { className: "new-task" });
````

- [ ] **Step 4: The button, and what comes after the press**

What Start has filed stays filed, whatever stops it. So after a refusal the page reads the plan again: the numbers on the lines and the message then name the same issues.

````diff
--- a/web/src/plan-page.ts
+++ b/web/src/plan-page.ts
@@ -1,16 +1,19 @@
 // SPDX-License-Identifier: Apache-2.0
 
 // One page to approve a plan (/plans/{id}): its project's page before the project runs. The steps, their order, the
-// amounts and the words are the broker's: the page adds nothing up. Titles and texts are somebody's words, set as text,
-// never as markup.
+// amounts and the words are the broker's: the page adds nothing up. Start files the issues, links them and has them
+// started, in as many requests as that takes, and ends on the project's page. Titles and texts are somebody's words,
+// set as text, never as markup.
 
-import { api, SignInRequired } from "./api";
-import { el } from "./controls";
+import { api, nav, SignInRequired } from "./api";
+import { busy } from "./busy";
+import { button, el, named } from "./controls";
 import { usd } from "./format";
 import { icon } from "./icons";
 import { INTROS } from "./intros";
+import { keepPlace } from "./keep";
 import { outLink } from "./links";
-import { readRefusal } from "./newtask";
+import { forgetTaskPlan, readRefusal, startRefusalCopy } from "./newtask";
 import { dotted, markOf, releaseItem, repoIn, type ProjectRelease } from "./projects";
 import { REFUSALS } from "./refusals";
 import { mountShell, tabTitle } from "./shell";
@@ -48,6 +51,11 @@ export interface PlanCheck {
   issues?: { index: number; body: string }[]; filed?: { index: number; toStart?: boolean }[]; approval?: PlanApproval;
 }
 
+interface PlanStarted {
+  more?: boolean; text?: string; project?: { id?: string; issue?: number; url?: string };
+  issues?: { index: number; issue: number; url: string }[];
+}
+
 // planRoute reads a plan's page out of a path: its id, or "" for any other path.
 export const planRoute = (pathname: string): string => pathname.match(/^\/plans\/([^/]+)$/)?.[1] ?? "";
 
@@ -56,10 +64,13 @@ const CHECK = "check?projects=1";
 
 // issueItem is one issue: a line that opens on what it waits for and its text.
 function issueItem(is: PlanIssue, v: PlanCheck, a: PlanApproval): HTMLLIElement {
+  const repo = a.repositories.find((r) => r.repository === is.repository);
   const name = repoIn(a.project.repository, is.repository) + (is.filed ? `#${is.filed.issue}` : "");
+  // A Start leaves the issues of a repository that is not the viewer's to start, and one that somebody filed by hand.
+  const left = !!a.label && (repo?.canStart === false || (!!is.filed && !v.filed?.some((f) => f.index === is.index && f.toStart)));
   const line = el("summary");
   line.append(el("span", { className: "project-ref", textContent: name }), el("span", { className: "project-title", textContent: is.title }),
-    el("span", { className: "plan-cost", textContent: dotted(is.workflow, is.outcome?.replace("-", " ") ?? "", usd(is.microUSD)) }));
+    el("span", { className: "plan-cost", textContent: dotted(is.workflow, is.outcome?.replace("-", " ") ?? "", left ? "not in this Start" : usd(is.microUSD)) }));
   const open = el("div", { className: "plan-open" });
   if (is.waits) {
     const waits = el("p", { className: "plan-waits" });
@@ -96,7 +107,7 @@ function projectPart(p: PlanApproval["project"]): HTMLElement {
   return umbrella;
 }
 
-// planBody is the page: the project, then the steps as the project's page shows them.
+// planBody is the page over its Start: the project, then the steps as the project's page shows them.
 function planBody(v: PlanCheck, a: PlanApproval): Node[] {
   const home = a.project.repository;
   const issues = a.steps.flatMap((s) => s.issues);
@@ -114,7 +125,8 @@ function planBody(v: PlanCheck, a: PlanApproval): Node[] {
   return [projectPart(a.project), steps];
 }
 
-// mountPlan renders /plans/{id}.
+// mountPlan renders /plans/{id}. What Start has filed stays filed whatever stops it, so that the next press, or the next
+// visit, goes on from there.
 export async function mountPlan(app: HTMLElement, id: string, get: typeof fetch = fetch, theme?: ThemeController): Promise<void> {
   const shell = mountShell(app, { section: "projects", title: "Plan", crumbs: [{ label: "Projects", href: "/projects" }, { label: "Plan" }], intro: INTROS.plan, get, theme });
   shell.main.append(loadingSkeleton("Loading the plan"));
@@ -142,18 +154,102 @@ export async function mountPlan(app: HTMLElement, id: string, get: typeof fetch
     if (page) shell.main.replaceChildren(page);
     return !!page;
   };
+  // leave goes to the project in place of the plan, which Back would only send there again.
+  const leave = (project?: string) => {
+    forgetTaskPlan(id);
+    nav.replace(project ? `/projects/${encodeURIComponent(project)}` : "/projects");
+  };
+
   const first = await send<PlanCheck>(CHECK, {}, (why) => `This plan is unavailable: ${why}.`);
   if (instead(first.error)) return;
   if (!first.is) return shell.main.replaceChildren(renderFetchError(first.message ?? "Signed out.", () => void mountPlan(app, id, get, theme)));
-  const v = first.is, a = v.approval;
-  if (!a) {
+  let v = first.is;
+  if (!v.approval) {
     return shell.main.replaceChildren(emptyState({ title: "This plan makes no project", action: el("a", { href: "/?new=1", textContent: "New task" }),
       body: "Start it where it was made: in New task, or from your coding agent." }));
   }
-  const title = a.project.id ? `Add to ${a.project.title}` : a.project.title;
-  document.title = tabTitle(title);
-  shell.header.querySelector("h1")!.textContent = title;
+  if (v.approval.started) return leave(v.approval.project.id);
+
   const body = el("div", { className: "project plan" });
-  body.append(...planBody(v, a));
-  shell.main.replaceChildren(body);
+  const does = el("div", { className: "plan-does", id: "plan-does" });
+  const said = el("p", { className: "plan-said" });
+  said.setAttribute("role", "status");
+  const startBtn = button("", "start-plan", () => void busy(startBtn, "Starting\u2026", start).then(paint));
+  startBtn.className = "primary";
+  startBtn.setAttribute("aria-describedby", does.id);
+  const press = el("div", { className: "plan-press" }); // what a phone keeps in sight while the plan is read
+  press.append(said);
+  const foot = named(el("section", { className: "plan-start" }), "Start");
+  foot.append(does, press);
+  shell.main.replaceChildren(body, foot);
+
+  // word is what the last press came to. whole: it says what is done and what comes next, in place of the broker's first
+  // sentence.
+  let word: { text?: string; bad?: boolean; whole?: boolean } = {};
+  let pressed = false;
+  const paint = () => {
+    const a = v.approval!;
+    if (a.started) return leave(a.project.id);
+    const title = a.project.id ? `Add to ${a.project.title}` : a.project.title;
+    document.title = tabTitle(title);
+    shell.header.querySelector("h1")!.textContent = title;
+    keepPlace(body, () => body.replaceChildren(...planBody(v, a)));
+    said.textContent = word.text ?? "";
+    said.dataset.tone = word.bad ? "bad" : "";
+    const lines = (a.does ?? []).slice(word.whole ? 1 : 0);
+    if (!v.canStart && v.canStartWhy !== "not_maintainer") lines.push(startRefusalCopy(v.canStartWhy)); // that one they say
+    does.replaceChildren(...lines.map((textContent) => el("p", { textContent })));
+    if (!a.label) startBtn.remove();
+    else if (!startBtn.isConnected) press.append(startBtn);
+    press.hidden = !a.label && !word.text;
+    if (pressed) return; // the button says so
+    startBtn.textContent = a.label ?? "";
+    startBtn.disabled = false;
+  };
+
+  const reread = async () => { v = (await send<PlanCheck>(CHECK, {}, String)).is ?? v; };
+
+  // note puts on the page what a request filed.
+  const note = (s: PlanStarted) => {
+    const a = v.approval!;
+    if (!a.project.id) Object.assign(a.project, { issue: s.project?.issue, url: s.project?.url });
+    for (const f of s.issues ?? []) {
+      const is = a.steps.flatMap((x) => x.issues).find((x) => x.index === f.index);
+      if (!is || is.filed) continue;
+      is.filed = { issue: f.issue, url: f.url };
+      v.filed = [...(v.filed ?? []), { index: f.index, toStart: true }];
+    }
+  };
+  const start = async (): Promise<void> => {
+    pressed = true;
+    word = {};
+    paint();
+    for (let held = 0; ;) {
+      const sent = await send<PlanStarted>("start", { hash: v.hash }, (why) => `Start did not finish: ${why}. Start again: nothing is filed twice.`);
+      if (sent.is && !sent.is.more) {
+        leave(sent.is.project?.id);
+        return new Promise(() => {}); // the button is busy until the page is gone
+      }
+      if (sent.is) {
+        held = 0;
+        note(sent.is);
+        word = { text: sent.is.text, whole: true };
+        paint();
+        continue;
+      }
+      if (sent.error === "start_running" && ++held <= 10) { // most often this page's own request, cut on its way
+        word = { text: "This plan is already being started, maybe in another tab.", whole: true };
+        paint();
+        await new Promise((done) => setTimeout(done, 3000));
+        continue;
+      }
+      if (instead(sent.error)) return;
+      word = sent.error === "plan_changed" ? { text: "The plan changed since you read it. Read it again, then start it." }
+        : { text: sent.message, bad: true, whole: !!sent.message };
+      await reread();
+      pressed = false;
+      return;
+    }
+  };
+  paint();
 }
````

- [ ] **Step 5: Keep the button in sight**

On a phone only the button is pinned. The sentences about it end the page.

````diff
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -1508,8 +1508,8 @@ table.rooms { width: calc(100% - 32px); margin: 0 16px; border-collapse: collaps
   .project-table td[data-label]::before { content: attr(data-label) " "; color: var(--muted-foreground); font-size: var(--text-small); }
 }
 /* A plan's page (plan-page.ts): the project's page before it runs. An issue is one line of its step, which opens on
-   its text. */
-.plan { max-width: 64rem; box-sizing: border-box; }
+   its text. What Start does, and its button, stay at the foot of the window. */
+.plan { max-width: 64rem; box-sizing: border-box; padding-bottom: 0; }
 .plan-umbrella { margin: 0 16px; }
 .plan-umbrella > p { margin: 0 0 8px; }
 .plan-issues { list-style: none; margin: 0; padding: 0; border: 1px solid var(--border); border-radius: var(--radius-md); background: var(--card); }
@@ -1528,6 +1528,22 @@ table.rooms { width: calc(100% - 32px); margin: 0 16px; border-collapse: collaps
 :is(.plan-open, .plan-umbrella) > pre { max-height: none; } /* what is approved is read whole */
 .plan-waits { display: flex; gap: 8px; color: var(--muted-foreground); font-size: var(--text-small); line-height: var(--leading-small); overflow-wrap: anywhere; }
 .plan-waits .icon { margin-top: 3px; }
+.plan-start {
+  position: sticky; bottom: calc(var(--dock-h, 0px) + 12px); z-index: 2; display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 0 24px; align-items: center;
+  max-width: calc(64rem - 32px); box-sizing: border-box; margin: 0 16px; padding: 12px 16px;
+  background: var(--surface-raised); border: 1px solid var(--border); border-radius: var(--radius-md); box-shadow: var(--shadow-dock);
+}
+/* What takes the focus clears the Start too. */
+:root:has(.plan-start) { scroll-padding-bottom: calc(var(--dock-h, 0px) + 128px); }
+.plan-press { display: contents; }
+.plan-start p { margin: 0; font-size: var(--text-small); line-height: var(--leading-small); overflow-wrap: anywhere; }
+.plan-does { grid-row: 2; display: grid; gap: 4px; color: var(--muted-foreground); }
+.plan-said[data-tone="bad"] { color: var(--destructive-text); }
+.plan-start button { min-height: 44px; padding: 0 18px; }
+.plan-start .primary { grid-area: 1 / 2 / span 2; font-weight: 700; }
+:is(.plan-does, .plan-said):empty { display: none; }
+/* One of the two alone stands level with the button. */
+.plan-does:empty + .plan-press > .plan-said, .plan-does:has(+ .plan-press > .plan-said:empty + .primary) { grid-row: 1 / span 2; }
 @media (max-width: 640px) {
   /* A phone puts a title under its repository and its cost, and the cost under the repository when the two do not fit. */
   .plan-issue summary { position: relative; display: flex; flex-wrap: wrap; justify-content: space-between; gap: 0 12px; padding: 10px 16px 10px 33px; }
@@ -1535,6 +1551,18 @@ table.rooms { width: calc(100% - 32px); margin: 0 16px; border-collapse: collaps
   .plan-issue .project-title { order: 1; flex: 1 0 100%; line-height: 22px; }
   .plan-cost { line-height: var(--leading-body); }
   .plan-open { padding-left: 16px; }
+  /* It keeps in sight what the press needs alone; the sentences about it are at the plan's end, and scroll. */
+  #app > main:has(> .plan-start) { flex: 1 0 auto; display: flex; flex-direction: column; }
+  .plan-start { display: contents; }
+  .plan-does { margin: 0 16px 16px; }
+  .plan-press {
+    position: sticky; bottom: var(--dock-h, 0px); z-index: 2; display: grid; gap: 8px; margin: auto -16px -16px; padding: 12px 16px;
+    background: var(--surface-raised); border-top: 1px solid var(--border); box-shadow: var(--shadow-dock);
+  }
+  .plan-start .primary { grid-area: auto; }
+}
+@media (max-height: 599.98px) {
+  .plan-start, .plan-press { position: static; }
 }
 
 /* Approval card: the plain-words block leads, the raw command folds under details. */
````

- [ ] **Step 6: Say it in the docs**

````diff
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -473,6 +473,12 @@ GitHub yet.
 - **An issue is one line** of its step (`issueItem`): the repository, the title, then the workflow and the most it
   may cost. It opens on what the issue waits for and on its whole text, so 20 issues stay readable. The repositories'
   names have one width (`--plan-ref`), and the titles line up from step to step.
+- **One button says everything:** **Start 7 issues, up to $35.70**, pinned at the foot of the window beside what it
+  does, in words. No dialog and no second question. A phone pins the button alone, and the words end the page. In a
+  window under 600 px high nothing is pinned.
+- **What the press came to** takes the place of those words: "3 of 8 filed" on the way, or what is filed, what stopped
+  it and what the next press does. A filed issue's number appears on its line.
+- It ends on the project's page, in its own place in the history: Back never leads to a plan that is started.
 
 ### Options
 An **Options** button opens a panel (`disclosure.ts`) for what is set once or rarely; its accessible name
--- a/website/content/docs/use/workflow/plans-and-splits.md
+++ b/website/content/docs/use/workflow/plans-and-splits.md
@@ -15,7 +15,7 @@ workflow or model.
 | You want | Use |
 |---|---|
 | A feature in 2 to 20 pull requests you can describe now | [A whole plan](#whole-plans) |
-| A feature in several repositories | [A handoff into a project]({{< relref "/docs/use/repositories/projects.md#file-work-into-a-project" >}}) |
+| A feature in several repositories | [A plan in a project](#plan-in-a-project) |
 | A plan you approve before any change | [Plan first](#plan-first) |
 | The factory to cut a wide issue into parts | [A split](#splits) |
 | A failed or shallow run tried again, harder | [Run again deeper](#step-up) |
@@ -51,6 +51,17 @@ Do not split a single pull request's steps into issues: an intermediate slice th
 alone fails. Keep those steps in the issue's `## Checklist`
 ([the template]({{< relref "/docs/use/workflow/writing-a-good-task.md#write-an-issue" >}})).
 
+## A plan in a project {#plan-in-a-project}
+
+A plan that goes into [a project]({{< relref "/docs/use/repositories/projects.md#file-work-into-a-project" >}}) has
+its own page, which your agent links to. Each issue shows its workflow and the most it may cost. Open one to read
+its text.
+
+**Start 7 issues, up to $35.70** files and links them all, then starts each one when its turn comes. Where you may
+not start tasks, they are filed and wait for the people the page names.
+
+If it stops halfway, press Start again: nothing is filed twice. The page lasts 24 hours.
+
 ## Plan first {#plan-first}
 
 Your platform turns this on: `plan-first` must be in the factory's `outcomes`, which holds only `change`
````

- [ ] **Step 7: See them pass, and build the bundle**

```bash
cd web && npx tsc --noEmit && npx vitest run test/plan-page.test.ts test/newtask.test.ts test/busy.test.ts && npm run build
```

```bash
bash hack/docs.sh
```

- [ ] **Step 8: Commit**

```bash
git add web internal/humanapi/ui/dist website/content/docs
git commit -m "feat(web): file, link and start a plan with one press"
```

## Task 3: An issue's workflow is changed on the page

**Files:**
- Modify: `web/src/plan-page.ts`, `web/src/newtask.ts`, `web/src/app.css`, `web/DESIGN.md`, `website/content/docs/use/workflow/plans-and-splits.md`
- Test: `web/test/plan-page.test.ts`, `web/test/newtask.test.ts`

**Interfaces:**
- Consumes the same check with `{"issue": 3, "workflow": "quick"}`, where `""` is the repository's default, or `{"issue": 3, "outcome": "plan-first"}`, where `"change"` takes it back. The answer is the whole plan, with a new hash
- Produces `choiceLabel(c: WorkflowChoice, isDefault: boolean, count: number): string`, exported from `newtask.ts`

- [ ] **Step 1: Write the failing tests**

````diff
--- a/web/test/newtask.test.ts
+++ b/web/test/newtask.test.ts
@@ -412,6 +412,12 @@ describe("a plan, before it starts", () => {
     expect(words(await planned(count, { activeChoice, workflow }), ".workflow-row").at(-1)).toBe(`Cost${want}`);
   });
 
+  it("says what a workflow is for, as a part of its line", async () => {
+    const root = await planned(1, { workflow: "standard", defaultChoice: standard, activeChoice: standard,
+      workflowChoices: [standard, { ...careful, description: "Planned first, judged before review. For wide or unclear tasks." }] });
+    expect(words(root, 'select[name="workflow"] option')[1]).toBe("careful (Planned first, judged before review. For wide or unclear tasks, up to $13.60)");
+  });
+
   it("says for each workflow what the four issues may spend", async () => {
     const root = await planned(4, { workflow: "standard", defaultChoice: standard, activeChoice: standard, workflowChoices: [standard, careful] });
     expect(words(root, 'select[name="workflow"] option')).toEqual(["standard (default, up to $5.10 each, $20.40 in all)", "careful (up to $13.60 each, $54.40 in all)"]);
--- a/web/test/plan-page.test.ts
+++ b/web/test/plan-page.test.ts
@@ -63,10 +63,13 @@ async function page(b: ReturnType<typeof broker>): Promise<HTMLElement> {
 const text = (e: Element | null | undefined) => e?.textContent?.replace(/\s+/g, " ").trim() ?? "";
 const row = (app: HTMLElement, n: number) => app.querySelector<HTMLElement>(`.plan-issue[data-keep="issue ${n}"]`)!;
 const cost = (app: HTMLElement, n: number) => text(row(app, n).querySelector(".plan-cost"));
+const workflow = (app: HTMLElement, n: number) => row(app, n).querySelector<HTMLSelectElement>('select[name="workflow"]');
+const planFirst = (app: HTMLElement, n: number) => row(app, n).querySelector<HTMLInputElement>('input[name="planFirst"]');
 const startButton = (app: HTMLElement) => app.querySelector<HTMLButtonElement>('button[data-act="start-plan"]');
 const said = (app: HTMLElement) => text(app.querySelector(".plan-said"));
 const does = (app: HTMLElement) => [...app.querySelectorAll(".plan-does > *")].map(text);
 const refs = (app: HTMLElement) => [1, 2, 3].map((n) => text(row(app, n).querySelector(".project-ref")));
+const pick = (s: HTMLSelectElement | null, value: string) => { s!.value = value; s!.dispatchEvent(new Event("change")); };
 
 let went: string[];
 beforeEach(() => {
@@ -136,6 +139,7 @@ describe("a plan's page", () => {
     }))]));
     expect([1, 2, 3].map((n) => cost(app, n))).toEqual(["standard · $5.10", "standard · $5.10", "standard · not in this Start"]);
     expect(does(app)).toEqual([DOES, others]);
+    expect(workflow(app, 3)).toBeNull(); // a maintainer's choice
   });
 
   it("has no Start when there is nothing to press, and says why", async () => {
@@ -192,6 +196,69 @@ describe("a plan's page", () => {
   });
 });
 
+describe("what may still change before the press", () => {
+  const quick = () => check(approval({ issues: 3, microUSD: 11_220_000, label: "Start 3 issues, up to $11.22" }, { 2: { workflow: "quick", microUSD: 1_020_000 } }), { hash: "sha256:2" });
+
+  it("gives an issue another workflow: its amount and the total follow", async () => {
+    const b = broker([check(), quick(), check()]);
+    const app = await page(b);
+    row(app, 2).querySelector("details")!.open = true;
+    expect([...workflow(app, 2)!.options].map((o) => o.textContent)).toEqual([
+      "standard (default, One implementer, one reviewer, up to $5.10)", "quick (One implementer, up to $1.02)"]);
+    workflow(app, 2)!.focus();
+    pick(workflow(app, 2), "quick");
+    expect(startButton(app)!.disabled).toBe(true); // nobody starts at an amount that is changing
+    await vi.waitFor(() => expect(cost(app, 2)).toBe("quick · $1.02"));
+    expect(b.asked("check").at(-1)).toEqual({ issue: 2, workflow: "quick" });
+    expect([startButton(app)!.textContent, startButton(app)!.disabled]).toEqual(["Start 3 issues, up to $11.22", false]);
+    expect(text(app.querySelector(".sr-only[role=status]"))).toBe("Start 3 issues, up to $11.22"); // for who cannot see it change
+    expect(row(app, 2).querySelector("details")!.open).toBe(true);
+    expect(document.activeElement).toBe(workflow(app, 2));
+
+    pick(workflow(app, 2), "standard"); // the repository's default has no name of its own on the wire
+    await vi.waitFor(() => expect(cost(app, 2)).toBe("standard · $5.10"));
+    expect(b.asked("check").at(-1)).toEqual({ issue: 2, workflow: "" });
+  });
+
+  it("asks an issue for a plan first, or not", async () => {
+    const b = broker([check(), check(approval({}, { 1: { outcome: "plan-first" } })), check()]);
+    const app = await page(b);
+    planFirst(app, 1)!.click();
+    await vi.waitFor(() => expect(cost(app, 1)).toBe("standard · plan first · $5.10"));
+    expect(planFirst(app, 1)!.checked).toBe(true);
+    planFirst(app, 1)!.click();
+    await vi.waitFor(() => expect(cost(app, 1)).toBe("standard · $5.10"));
+    expect(b.asked("check").slice(1)).toEqual([{ issue: 1, outcome: "plan-first" }, { issue: 1, outcome: "change" }]);
+  });
+
+  it("sends one change at a time, and draws the plan once all are in", async () => {
+    let first!: (c: PlanCheck) => void;
+    const both = check(approval({ label: "Start 3 issues, up to $7.14" }, { 1: { workflow: "quick", microUSD: 1_020_000 }, 2: { workflow: "quick", microUSD: 1_020_000 } }));
+    const b = broker([check(), new Promise<PlanCheck>((done) => { first = done; }), both]);
+    const app = await page(b);
+    pick(workflow(app, 2), "quick");
+    pick(workflow(app, 1), "quick");
+    await Promise.resolve();
+    expect(b.asked("check")).toHaveLength(2); // the page's own, and the first change
+    first(quick());
+    await vi.waitFor(() => expect(startButton(app)!.textContent).toBe("Start 3 issues, up to $7.14"));
+    expect(b.asked("check").slice(1)).toEqual([{ issue: 2, workflow: "quick" }, { issue: 1, workflow: "quick" }]);
+    expect(startButton(app)!.disabled).toBe(false);
+  });
+
+  it("keeps the plan it has when a change is refused or lost, and says so", async () => {
+    const b = broker([check(), no(503, "catalogue_unavailable", "The factory did not answer."), new Error("offline")]);
+    const app = await page(b);
+    pick(workflow(app, 2), "quick");
+    await vi.waitFor(() => expect(said(app)).toBe("The factory did not answer."));
+    expect([workflow(app, 2)!.value, cost(app, 2), startButton(app)!.disabled]).toEqual(["standard", "standard · $5.10", false]);
+    expect(does(app)).toEqual([DOES]);
+    planFirst(app, 2)!.click();
+    await vi.waitFor(() => expect(said(app)).toBe("The plan is not changed: offline. Try again."));
+    expect(planFirst(app, 2)!.checked).toBe(false);
+  });
+});
+
 describe("one press", () => {
   const more = (n: number, issues: unknown[]) => filed({ more: true, text: `${n} of 4 filed`, project: { id: "", ...filedAs(1230) }, issues });
   const one = { index: 1, ...filedAs(1231) }, two = { index: 2, ...filedAs(1232) }, three = { index: 3, ...filedAs(77, W) };
@@ -209,6 +276,7 @@ describe("one press", () => {
     sessionStorage.setItem(draftKey, JSON.stringify({ text: "runs on spot nodes", plan: "h1" }));
     press(app);
     expect([startButton(app)!.textContent, startButton(app)!.disabled]).toEqual(["Starting…", true]);
+    expect(workflow(app, 1)).toBeNull(); // what is being filed does not change any more
     await vi.waitFor(() => expect(said(app)).toBe("3 of 4 filed"));
     expect(does(app)).toEqual([]);
     expect(refs(app)).toEqual(["platform#1231", "platform#1232", "web"]);
@@ -309,6 +377,7 @@ describe("one press", () => {
     const app = await page(broker([cut(one)]));
     expect(text(row(app, 1).querySelector(".project-ref"))).toBe("platform#1231");
     expect([...row(app, 1).querySelectorAll("a")].map((a) => [text(a), a.getAttribute("href")])).toEqual([["Open platform#1231 on GitHub ↗", one.url]]);
+    expect(app.querySelector("select, input")).toBeNull();
     expect(text(app.querySelector(".plan-umbrella a"))).toBe("Open platform#1230 on GitHub ↗");
     expect(does(app)).toEqual(["2 of 4 are filed already. Start files the rest, links them in this order, and starts each one when its turn comes."]);
     expect(startButton(app)).not.toBeNull();
````

- [ ] **Step 2: See them fail**

```bash
cd web && npx vitest run test/plan-page.test.ts test/newtask.test.ts
```

Expected: 5 tests fail. Four find no choice on the page, such as `Cannot set properties of null (setting 'value')`. The fifth is about a full stop inside a workflow's label.

- [ ] **Step 3: The two choices**

- Choices go one after the other, since each makes a new plan of the one before. The button waits for the last one.
- Once an issue is on GitHub the plan does not change any more, and the choices are gone.
- A repository that gives you one workflow or none shows no list.

````diff
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -1528,6 +1528,8 @@ table.rooms { width: calc(100% - 32px); margin: 0 16px; border-collapse: collaps
 :is(.plan-open, .plan-umbrella) > pre { max-height: none; } /* what is approved is read whole */
 .plan-waits { display: flex; gap: 8px; color: var(--muted-foreground); font-size: var(--text-small); line-height: var(--leading-small); overflow-wrap: anywhere; }
 .plan-waits .icon { margin-top: 3px; }
+.plan-open .new-task-options { align-items: end; }
+.plan-open :is(select, .new-task-check) { min-height: var(--hit); }
 .plan-start {
   position: sticky; bottom: calc(var(--dock-h, 0px) + 12px); z-index: 2; display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 0 24px; align-items: center;
   max-width: calc(64rem - 32px); box-sizing: border-box; margin: 0 16px; padding: 12px 16px;
--- a/web/src/newtask.ts
+++ b/web/src/newtask.ts
@@ -174,10 +174,10 @@ const issueCount = (checked: HandoffCheckResponse): number => checked.wholePlans
 const upTo = (eachUSD: number, count: number): string =>
   `up to ${usd(eachUSD * 1e6)}${count > 1 ? ` each, ${usd(eachUSD * count * 1e6)} in all` : ""}`;
 
-function choiceLabel(c: WorkflowChoice, isDefault: boolean, count: number): string {
+export function choiceLabel(c: WorkflowChoice, isDefault: boolean, count: number): string {
   const parts: string[] = [];
   if (isDefault) parts.push("default");
-  if (c.description) parts.push(c.description);
+  if (c.description) parts.push(c.description.replace(/\.$/, ""));
   if (c.ceilingUSD && c.ceilingUSD > 0) parts.push(upTo(c.ceilingUSD, count));
   return parts.length > 0 ? `${c.name} (${parts.join(", ")})` : c.name;
 }
--- a/web/src/plan-page.ts
+++ b/web/src/plan-page.ts
@@ -7,13 +7,13 @@
 
 import { api, nav, SignInRequired } from "./api";
 import { busy } from "./busy";
-import { button, el, named } from "./controls";
+import { button, el, labelled, named } from "./controls";
 import { usd } from "./format";
 import { icon } from "./icons";
 import { INTROS } from "./intros";
 import { keepPlace } from "./keep";
 import { outLink } from "./links";
-import { forgetTaskPlan, readRefusal, startRefusalCopy } from "./newtask";
+import { choiceLabel, forgetTaskPlan, readRefusal, startRefusalCopy } from "./newtask";
 import { dotted, markOf, releaseItem, repoIn, type ProjectRelease } from "./projects";
 import { REFUSALS } from "./refusals";
 import { mountShell, tabTitle } from "./shell";
@@ -56,14 +56,16 @@ interface PlanStarted {
   issues?: { index: number; issue: number; url: string }[];
 }
 
+type Change = { issue: number; workflow?: string; outcome?: string };
+
 // planRoute reads a plan's page out of a path: its id, or "" for any other path.
 export const planRoute = (pathname: string): string => pathname.match(/^\/plans\/([^/]+)$/)?.[1] ?? "";
 
 // A plan in a project is read and changed in one place. projects=1 says that this page can show it.
 const CHECK = "check?projects=1";
 
-// issueItem is one issue: a line that opens on what it waits for and its text.
-function issueItem(is: PlanIssue, v: PlanCheck, a: PlanApproval): HTMLLIElement {
+// issueItem is one issue: a line that opens on what it waits for, what may still change, and its text.
+function issueItem(is: PlanIssue, v: PlanCheck, a: PlanApproval, fixed: boolean, change: (c: Change) => void): HTMLLIElement {
   const repo = a.repositories.find((r) => r.repository === is.repository);
   const name = repoIn(a.project.repository, is.repository) + (is.filed ? `#${is.filed.issue}` : "");
   // A Start leaves the issues of a repository that is not the viewer's to start, and one that somebody filed by hand.
@@ -78,6 +80,7 @@ function issueItem(is: PlanIssue, v: PlanCheck, a: PlanApproval): HTMLLIElement
     open.append(waits);
   }
   if (is.filed) open.append(onGitHub(name, is.filed.url));
+  if (!fixed) open.append(issueOptions(is, repo?.workflows ?? [], change));
   open.append(el("pre", { className: "new-task-body", textContent: v.issues?.find((i) => i.index === is.index)?.body ?? "" }));
   const fold = el("details");
   fold.append(line, open);
@@ -93,6 +96,26 @@ function onGitHub(name: string, url: string): HTMLElement {
   return p;
 }
 
+// issueOptions are the two choices an issue has before anything of its plan is filed.
+function issueOptions(is: PlanIssue, workflows: NonNullable<PlanRepository["workflows"]>, change: (c: Change) => void): HTMLElement {
+  const options = el("div", { className: "new-task-options" });
+  if (workflows.length > 1) {
+    const pick = named(el("select", { name: "workflow" }), `Workflow: ${is.title}`);
+    pick.append(...workflows.map((w, i) => el("option", { value: w.name, selected: w.name === is.workflow,
+      textContent: choiceLabel({ name: w.name, description: w.description, ceilingUSD: w.microUSD / 1e6 }, i === 0, 1) })));
+    pick.onchange = () => change({ issue: is.index, workflow: pick.selectedIndex === 0 ? "" : pick.value });
+    options.append(labelled("Workflow", pick));
+  }
+  if (!is.outcome || is.outcome === "plan-first") {
+    const first = named(el("input", { type: "checkbox", name: "planFirst", checked: !!is.outcome }), `Plan first: ${is.title}`);
+    first.onchange = () => change({ issue: is.index, outcome: first.checked ? "plan-first" : "change" });
+    const label = el("label", { className: "new-task-check" });
+    label.append(first, " Plan first");
+    options.append(label);
+  }
+  return options;
+}
+
 // projectPart is the project that the issues go into: the one they are added to, or the umbrella issue that makes it.
 function projectPart(p: PlanApproval["project"]): HTMLElement {
   if (p.id) {
@@ -108,14 +131,16 @@ function projectPart(p: PlanApproval["project"]): HTMLElement {
 }
 
 // planBody is the page over its Start: the project, then the steps as the project's page shows them.
-function planBody(v: PlanCheck, a: PlanApproval): Node[] {
+function planBody(v: PlanCheck, a: PlanApproval, pressed: boolean, change: (c: Change) => void): Node[] {
   const home = a.project.repository;
   const issues = a.steps.flatMap((s) => s.issues);
+  // Once one of them is on GitHub, or on its way there, the plan does not change any more.
+  const fixed = pressed || issues.some((is) => is.filed) || (!a.project.id && !!a.project.issue);
   const steps = el("ol", { className: "rooms project-steps" });
   steps.append(...a.steps.flatMap((s) => {
     const li = el("li", { className: "project-step" });
     const list = el("ul", { className: "plan-issues" });
-    list.append(...s.issues.map((is) => issueItem(is, v, a)));
+    list.append(...s.issues.map((is) => issueItem(is, v, a, fixed, change)));
     li.append(markOf(String(s.number)), el("h2", { className: "project-step-name", textContent: `Step ${s.number}` }), list);
     return [...(s.releases ?? []).map((r) => releaseItem(r, s.number, home)), li];
   }));
@@ -125,8 +150,8 @@ function planBody(v: PlanCheck, a: PlanApproval): Node[] {
   return [projectPart(a.project), steps];
 }
 
-// mountPlan renders /plans/{id}. What Start has filed stays filed whatever stops it, so that the next press, or the next
-// visit, goes on from there.
+// mountPlan renders /plans/{id}. Each change is sent at once, and the broker's answer is the whole plan again. What
+// Start has filed stays filed whatever stops it, so that the next press, or the next visit, goes on from there.
 export async function mountPlan(app: HTMLElement, id: string, get: typeof fetch = fetch, theme?: ThemeController): Promise<void> {
   const shell = mountShell(app, { section: "projects", title: "Plan", crumbs: [{ label: "Projects", href: "/projects" }, { label: "Plan" }], intro: INTROS.plan, get, theme });
   shell.main.append(loadingSkeleton("Loading the plan"));
@@ -172,28 +197,28 @@ export async function mountPlan(app: HTMLElement, id: string, get: typeof fetch
 
   const body = el("div", { className: "project plan" });
   const does = el("div", { className: "plan-does", id: "plan-does" });
-  const said = el("p", { className: "plan-said" });
-  said.setAttribute("role", "status");
+  const said = el("p", { className: "plan-said" }), live = el("p", { className: "sr-only" });
+  for (const line of [said, live]) line.setAttribute("role", "status");
   const startBtn = button("", "start-plan", () => void busy(startBtn, "Starting\u2026", start).then(paint));
   startBtn.className = "primary";
   startBtn.setAttribute("aria-describedby", does.id);
   const press = el("div", { className: "plan-press" }); // what a phone keeps in sight while the plan is read
   press.append(said);
   const foot = named(el("section", { className: "plan-start" }), "Start");
-  foot.append(does, press);
+  foot.append(does, press, live);
   shell.main.replaceChildren(body, foot);
 
-  // word is what the last press came to. whole: it says what is done and what comes next, in place of the broker's first
-  // sentence.
+  // word is what the last press or change came to. whole: a press, which says what is done and what comes next, in place
+  // of the broker's first sentence.
   let word: { text?: string; bad?: boolean; whole?: boolean } = {};
-  let pressed = false;
+  let pressed = false, changing = 0;
   const paint = () => {
     const a = v.approval!;
     if (a.started) return leave(a.project.id);
     const title = a.project.id ? `Add to ${a.project.title}` : a.project.title;
     document.title = tabTitle(title);
     shell.header.querySelector("h1")!.textContent = title;
-    keepPlace(body, () => body.replaceChildren(...planBody(v, a)));
+    keepPlace(body, () => body.replaceChildren(...planBody(v, a, pressed, change)));
     said.textContent = word.text ?? "";
     said.dataset.tone = word.bad ? "bad" : "";
     const lines = (a.does ?? []).slice(word.whole ? 1 : 0);
@@ -204,11 +229,28 @@ export async function mountPlan(app: HTMLElement, id: string, get: typeof fetch
     press.hidden = !a.label && !word.text;
     if (pressed) return; // the button says so
     startBtn.textContent = a.label ?? "";
-    startBtn.disabled = false;
+    startBtn.disabled = changing > 0;
   };
 
   const reread = async () => { v = (await send<PlanCheck>(CHECK, {}, String)).is ?? v; };
 
+  // Changes go one after the other: each makes a new plan of the one before. Nothing starts until the last is in.
+  let last = Promise.resolve();
+  const change = (c: Change) => {
+    if (gone) return;
+    changing++;
+    startBtn.disabled = true;
+    word = {};
+    last = last.then(async () => {
+      if (gone) return;
+      const sent = await send<PlanCheck>(CHECK, c, (why) => `The plan is not changed: ${why}. Try again.`);
+      if (gone || instead(sent.error)) return;
+      v = sent.is ?? v;
+      if (sent.message) word = { text: sent.message, bad: true };
+      if (--changing > 0) return;
+      paint();
+      live.textContent = v.approval?.label ?? "";
+    });
+  };
+
   // note puts on the page what a request filed.
   const note = (s: PlanStarted) => {
     const a = v.approval!;
````

- [ ] **Step 4: Say it in the docs**

````diff
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -478,6 +478,8 @@ GitHub yet.
   window under 600 px high nothing is pinned.
 - **What the press came to** takes the place of those words: "3 of 8 filed" on the way, or what is filed, what stopped
   it and what the next press does. A filed issue's number appears on its line.
+- **A choice is sent at once** and draws the plan again. The button waits for the last answer: nobody starts at an
+  amount that is changing, and the page adds nothing up.
 - It ends on the project's page, in its own place in the history: Back never leads to a plan that is started.
 
 ### Options
--- a/website/content/docs/use/workflow/plans-and-splits.md
+++ b/website/content/docs/use/workflow/plans-and-splits.md
@@ -55,7 +55,7 @@ alone fails. Keep those steps in the issue's `## Checklist`
 
 A plan that goes into [a project]({{< relref "/docs/use/repositories/projects.md#file-work-into-a-project" >}}) has
 its own page, which your agent links to. Each issue shows its workflow and the most it may cost. Open one to read
-its text.
+its text or to change its workflow.
 
 **Start 7 issues, up to $35.70** files and links them all, then starts each one when its turn comes. Where you may
 not start tasks, they are filed and wait for the people the page names.
````

- [ ] **Step 5: See them pass, and build the bundle**

```bash
cd web && npx tsc --noEmit && npx vitest run test/plan-page.test.ts test/newtask.test.ts && npm run build
```

```bash
bash hack/docs.sh
```

- [ ] **Step 6: Look at it**

The page is complete now. Make a throwaway one with canned answers. Its choices and its button work. Do not commit it.

`web/preview/plan.ts`:

```ts
import { mountPlan, type PlanApproval, type PlanCheck, type PlanIssue, type PlanStep } from "../src/plan-page";
import { initTheme } from "../src/theme";

const P = "acme/platform", W = "acme/web", I = "acme/infra";
const workflows = [
  { name: "standard", description: "One implementer, one reviewer.", microUSD: 5_100_000 },
  { name: "quick", description: "One implementer. For changes a check can verify.", microUSD: 1_020_000 },
  { name: "careful", description: "Planned first, judged before review. For wide or unclear tasks.", microUSD: 13_600_000 },
];
const page = new URLSearchParams(location.search).get("page") ?? "seven";
const issue = (index: number, repository: string, title: string, waits?: string): PlanIssue =>
  ({ index, repository, title, waits, workflow: "standard", microUSD: 5_100_000 });
const release = (repository: string, text: string, waitedBy: number) =>
  [{ repository, state: "waiting" as const, title: `You release ${repository.split("/")[1]}`, text, waitedBy }];
const first = "Read cache prices from the config", count = "Count cache reads in the run meter", share = "Show <b>cache share</b> on the task page";
const seven: PlanStep[] = [
  { number: 1, issues: [issue(1, P, first)] },
  { number: 2, issues: [issue(2, P, count, `Waits for “${first}”`), issue(3, P, share, `Waits for “${first}”`)] },
  { number: 3, issues: [issue(4, P, "Document cache pricing", `Waits for “${count}” and “${share}”`)] },
  { number: 4, releases: release(P, "once 3 of its 4 issues are merged. Maku sees the new version by itself.", 2),
    issues: [issue(5, W, "Set the cache-read prices", `Waits for a platform release with “${count}”`), issue(6, W, "Add cache cost to the dashboard", `Waits for a platform release with “${share}”`)] },
  { number: 5, releases: release(W, "once its 2 issues are merged.", 1), issues: [issue(7, I, "Pin the new web", "Waits for a web release")] },
];
const twenty: PlanStep[] = [1, 2, 3, 4, 5].map((number) => ({ number, issues: [0, 1, 2, 3].map((n) =>
  issue(number * 4 - 3 + n, [P, W, I][(number + n) % 3], `importer: part ${number * 4 - 3 + n} of reading a customer's file, whatever its size`)) }));
const two: PlanStep[] = [{ number: 1, issues: [issue(1, P, count)] },
  { number: 2, releases: release(P, "once its issue is merged.", 1), issues: [issue(2, W, "Set the cache-read prices", `Waits for a platform release with “${count}”`)] }];
const steps = page === "twenty" ? twenty : page === "two" ? two : seven, issues = steps.flatMap((s) => s.issues);
const repositories = [...new Set(issues.map((is) => is.repository))];

// The broker's part, with its words: the page computes none of this.
const approval = (): PlanApproval => {
  const mine = issues.filter((is) => page !== "partly" || is.repository !== I), filed = issues.filter((is) => is.filed).length;
  const microUSD = mine.reduce((sum, is) => sum + is.microUSD, 0), then = "links them in this order, and starts each one when its turn comes.";
  return { steps, issues: mine.length, microUSD, label: `Start ${mine.length} issues, up to $${(microUSD / 1e6).toFixed(2)}`,
    project: { title: "Price cache reads", repository: P, body: "Cached tokens cost a tenth of the others.\n\nDone when a run's page shows what the invoice says.",
      ...(filed ? { issue: 1230, url: `https://github.com/${P}/issues/1230` } : {}) },
    does: [filed ? `${filed + 1} of ${issues.length + 1} are filed already. Start files the rest, ${then}`
      : `Maku files an umbrella issue and ${issues.length} issues in ${repositories.length} repositories, ${then}`,
    ...(page === "partly" ? ["You can't start tasks in infra: its issue waits until @sam or @kim starts it from the project's page."] : [])],
    repositories: repositories.map((repository) => ({ repository, canStart: page !== "partly" || repository !== I, workflows })) };
};
const check = (): PlanCheck => ({ id: "p1", hash: "h1", canStart: true, approval: approval(), filed: issues.filter((is) => is.filed).map(({ index }) => ({ index, toStart: true })),
  issues: issues.map(({ index }) => ({ index, body: "## Goal\nWho reads it knows <b>what to do</b>.\n\n## Acceptance check\n- `go test ./...` passes" })) });
const answer = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });
let stops = page === "failed"; // GitHub stops the first press
const get = (async (url: RequestInfo | URL, init?: RequestInit) => {
  const route = String(url), sent = JSON.parse(String(init?.body ?? "{}"));
  if (route.includes("/check")) {
    const is = issues.find((x) => x.index === sent.issue), w = workflows.find((x) => x.name === sent.workflow) ?? workflows[0];
    if (is && sent.workflow !== undefined) Object.assign(is, { workflow: w.name, microUSD: w.microUSD });
    if (is && sent.outcome) is.outcome = sent.outcome === "change" ? undefined : sent.outcome;
    return answer(check());
  }
  if (!route.endsWith("/start")) return answer({}, 404);
  await new Promise((done) => setTimeout(done, 1500));
  const left = issues.filter((is) => !is.filed);
  for (const is of left.slice(0, 3)) is.filed = { issue: 100 + is.index, url: `https://github.com/${is.repository}/issues/${100 + is.index}` };
  if (stops) {
    stops = false;
    return answer({ error: "start_failed", message: "3 of 7 issues are filed: #101, #102 and #103. GitHub did not take the next one. Start again to file the rest." }, 503);
  }
  const filed = issues.flatMap((is) => is.filed ? [{ index: is.index, ...is.filed }] : []);
  return answer(left.length ? { more: true, text: `${filed.length + 1} of ${issues.length + 1} filed`, project: { issue: 1230, url: `https://github.com/${P}/issues/1230` }, issues: filed }
    : { project: { id: "k3f7a2qz" }, issues: filed }, 201);
}) as typeof fetch;
void mountPlan(document.getElementById("app")!, "p1", get, initTheme());
```

```bash
cd web
cat > preview/plan.html <<'HTML'
<!doctype html>
<html lang="en">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<link rel="stylesheet" href="/src/app.css">
<body><div id="app"></div><script type="module" src="/preview/plan.js"></script></body>
</html>
HTML
npx esbuild preview/plan.ts --bundle --format=esm --target=es2022 --outdir=preview
node preview/serve.mjs   # then open http://127.0.0.1:4180/preview/plan.html, and ?page=two, twenty, partly or failed
```

Check in light, in dark and at 390 px:

| Do | Expected |
|---|---|
| Open the page | Seven issues in five steps, one line each, and "You release platform" before step 4. At the foot of the window: what Start does, and **Start 7 issues, up to $35.70** |
| Open the second issue, and choose `careful` | Its line says "careful · $13.60", and the button "Start 7 issues, up to $44.20". The issue stays open, and the page does not move |
| Press the button | "Starting…", then "4 of 8 filed", "7 of 8 filed" and "8 of 8 filed", with the numbers on the lines. Then the address is `/projects/k3f7a2qz`, which this server does not have |
| Open `?page=failed` and press | "3 of 7 issues are filed: #101, #102 and #103. …", and those three lines have their numbers. The next press files the rest |
| Open `?page=partly` | "Start 6 issues, up to $30.60". The last line says "not in this Start", and the foot says who can start it |
| Open `?page=twenty` | 20 lines, each readable, and the button always in sight |
| Do all of it with the keyboard alone | The order is the one the eye reads, and the button never covers what has the focus |
| Look at the phone | Only the button is pinned. Nothing scrolls sideways |

`<b>` must show as text. Then stop the server and remove the three files:

```bash
rm web/preview/plan.ts web/preview/plan.html web/preview/plan.js
```

- [ ] **Step 7: Commit**

```bash
git add web internal/humanapi/ui/dist website/content/docs
git commit -m "feat(web): change an issue's workflow on the plan's page"
```

## Task 4: New task leads to the page

**Files:**
- Modify: `web/src/newtask.ts`, `web/DESIGN.md`, `website/content/docs/use/repositories/projects.md`, `website/content/docs/use/interfaces/web-ui.md`
- Test: `web/test/newtask.test.ts`

**Interfaces:**
- Consumes `approval` in the answer of `POST /api/handoffs/{id}/check`. New task does not send `projects=1`: its plans have one repository and make no project
- Produces nothing for others

One rule decides, in the broker and here: a plan with an `approval` starts on its own page, and one without it starts in New task as before. So a factory without model prices keeps the old way.

- [ ] **Step 1: Write the failing test**

````diff
--- a/web/test/newtask.test.ts
+++ b/web/test/newtask.test.ts
@@ -1,6 +1,7 @@
 // SPDX-License-Identifier: Apache-2.0
 
 import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
+import { nav } from "../src/api";
 import { offerTaskRooms, draftKey, forgetTaskPlan, newTaskForm, offerServedRepositories, prefillTaskProject, restoreTaskPlan, setTaskProject } from "../src/newtask";
 
 function jsonResp(body: unknown, status = 200): Response {
@@ -670,6 +671,31 @@ describe("New task into a project", () => {
       "https://github.com/acme/web/issues/43", "https://github.com/acme/platform/issues/412"]);
   });
 
+  // A plan in a project has its own page, except in a factory with no model prices: the tests above.
+  it("leaves a plan that has a page of its own to that page", async () => {
+    const went = vi.spyOn(nav, "go").mockImplementation(() => {});
+    const calls: { url: string; body: Record<string, unknown> }[] = [];
+    const get = broker(calls, checked({ project, approval: { label: "Start 1 issue, up to $5.10" } }), undefined) as unknown as typeof fetch;
+    const root = newTaskForm(get);
+    setTaskProject(root, { id: project.id, title: project.title });
+    root.querySelector("textarea")!.value = "fix the dead install link";
+    root.querySelector("form")!.requestSubmit();
+    await vi.waitFor(() => expect(went.mock.calls).toEqual([["/plans/h1"]]));
+    expect(root.querySelector(".workflow-card, [data-act='start-task']")).toBeNull(); // it is started there
+
+    const again = newTaskForm(get);
+    restoreTaskPlan(again);
+    await vi.waitFor(() => expect(again.querySelector(".new-task-filed")?.textContent).toBe("The plan is ready. Read it, then start it"));
+    expect(again.querySelector(".new-task-filed a")?.getAttribute("href")).toBe("/plans/h1");
+    expect(went).toHaveBeenCalledTimes(1); // who came back stays here
+    const text = again.querySelector("textarea")!, stale = again.querySelector<HTMLElement>(".new-task-stale")!;
+    expect([text.value, stale.hidden]).toEqual(["fix the dead install link", true]);
+    text.value = "fix every link";
+    text.dispatchEvent(new Event("input"));
+    expect(stale.hidden).toBe(false);
+    went.mockRestore();
+  });
+
   it("drops a draft once its plan is started on the plan's page, and no other", () => {
     const draft = JSON.stringify({ text: "fix the dead install link", plan: "h1" });
     sessionStorage.setItem(draftKey, draft);
````

- [ ] **Step 2: See it fail**

```bash
cd web && npx vitest run test/newtask.test.ts
```

Expected: one test fails, with `expected [] to deeply equal [ [ '/plans/h1' ] ]`: the form goes nowhere.

- [ ] **Step 3: Go to the page**

The form goes there by itself only when the plan has just arrived. Whoever comes back to the form finds a link, and the draft is still there.

````diff
--- a/web/src/newtask.ts
+++ b/web/src/newtask.ts
@@ -9,7 +9,7 @@
 import { actOnTip, fetchAdvice, type Tip } from "./advice-api";
 import { outLink } from "./links";
 import { usd } from "./format";
-import { api, SignInRequired } from "./api";
+import { api, nav, SignInRequired } from "./api";
 import { busy as waiting } from "./busy";
 import { button, el, labelled, named } from "./controls";
 import { icon } from "./icons";
@@ -94,6 +94,7 @@ interface HandoffCheckResponse {
   body?: string;
   repository?: string;
   project?: HandoffProject;
+  approval?: object; // a plan in a project that is read and started on a page of its own (plan-page.ts)
   filed?: FiledIssue[]; // filed already, by an earlier start from anywhere: a start files only the rest
   tip?: Tip;
   plan?: {
@@ -544,6 +545,20 @@ export function newTaskForm(get: typeof fetch = fetch, repos: string[] = [],
     void checkHandoff(currentId, {}, false);
   } });
 
+  // renderReady leads to the page of a plan that has its own, at once when the plan has just arrived.
+  const renderReady = (checked: HandoffCheckResponse, arrived: boolean) => {
+    currentChecked = checked;
+    plan = checked.id;
+    keep(); // the way back from there ends here
+    const href = `/plans/${encodeURIComponent(plan)}`;
+    const line = el("p", { className: "new-task-filed", textContent: "The plan is ready. " });
+    line.append(el("a", { href, textContent: "Read it, then start it" }));
+    preview.hidden = false;
+    preview.replaceChildren(line, stale);
+    checkStale();
+    if (arrived) nav.go(href);
+  };
+
   const renderNotLinked = () => {
     preview.hidden = false;
     preview.replaceChildren(linkGitHubNotice());
@@ -726,7 +741,8 @@ export function newTaskForm(get: typeof fetch = fetch, repos: string[] = [],
         return;
       }
       const checked = (await r.json()) as HandoffCheckResponse;
-      renderChecked(checked, arrived);
+      if (checked.approval) renderReady(checked, arrived);
+      else renderChecked(checked, arrived);
     } catch (err) {
       if (!(err instanceof SignInRequired)) {
         showNotice(`Could not check the plan: ${err instanceof Error ? err.message : String(err)}`);
````

- [ ] **Step 4: Say it in the docs**

````diff
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -377,6 +377,7 @@ not act gets no button to press: one line above the table says who may.
 - **Focus:** the ring below.
 - **A draft is never lost:** the New task form keeps its text, repository, project and plan in
   `sessionStorage`, and the address says it is open (`?new=1`). Starting the task drops the draft.
+  A plan in a project opens on its own page, and the form keeps the link.
   A plan takes the focus when it arrives; once the request changes, it says it is out of date and Start waits.
 - **An act on its way:** `busy` (`busy.ts`): the pressed button is disabled and `aria-busy`, and its
   label says what it does ("Planning…", "Approving…"). The answer, good or bad, is one line with
--- a/website/content/docs/use/interfaces/web-ui.md
+++ b/website/content/docs/use/interfaces/web-ui.md
@@ -80,13 +80,14 @@ that need you: `(2) Rooms · Maku`. An install with an unsafe setting shows a ba
    **Accept recommendation**.
 2. Click an issue's title to read its text. A plan of several pull requests says what each issue may
    spend and all of them together (`up to $5.10 each, $20.40 in all`), and when each one starts
-   (`2 of 4 · starts after 1`).
+   (`2 of 4 · starts after 1`). A plan in a project opens on
+   [its own page]({{< relref "/docs/use/workflow/plans-and-splits.md#plan-in-a-project" >}}).
 3. Maintainers (or writers, where the factory allows it) get **Start** or **Start all N**. The
    broker files the issues for your GitHub login and labels them; otherwise the form says whom to ask.
-4. The form then links the task's room as soon as the list has it.
+4. The form then links the task's room once the list has it.
 
 If GitHub stops in the middle of a plan, the form shows the issues it has, with links, and the button
-becomes **File the rest**. A plan is filed once: pressing Start again never files an issue twice.
+becomes **File the rest**. Pressing Start again never files an issue twice.
 
 Nothing runs before you press Start. If you change the request after Plan, the plan is marked out of
 date and Start waits for a new one.
--- a/website/content/docs/use/repositories/projects.md
+++ b/website/content/docs/use/repositories/projects.md
@@ -124,7 +124,7 @@ its id (`maku projects` lists it), by its umbrella issue as `owner/name#N`, or b
 | From | How |
 |---|---|
 | A coding agent | Ask it to hand the work to Maku "in the project `acme/platform#412`". It calls `handoff` with `project`, and `start` files the issues for your linked GitHub login |
-| The web UI | Open the project and choose **New task**. The form opens with a `Project:` line; **Remove** drops it |
+| The web UI | Open the project and choose **New task**. The form opens with a `Project:` line; **Remove** drops it. You start the plan on [its own page]({{< relref "/docs/use/workflow/plans-and-splits.md#plan-in-a-project" >}}) |
 | A terminal | `maku start --project acme/platform#412 "fix the dead install link"` |
 
 One handoff holds up to 20 issues, in several repositories of one GitHub owner. Ask for a new project
````

- [ ] **Step 5: See it pass, and build the bundle**

```bash
cd web && npx tsc --noEmit && npx vitest run test/newtask.test.ts test/plan-page.test.ts && npm run build
```

```bash
bash hack/docs.sh
bash hack/vocabulary.sh
bash hack/claims.sh
bash hack/names.sh
```

- [ ] **Step 6: Commit**

```bash
git add web internal/humanapi/ui/dist website/content/docs
git commit -m "feat(web): open a project's plan on its own page from New task"
```

## Task 5: The gate, the pull request and the first real use

- [ ] **Step 1: Run the gate**

```bash
systemd-run --user --scope --quiet -p MemoryMax=6G -p MemorySwapMax=0 -- task check
```

Expected: exit 0. Docker must run, for the store tests.

- [ ] **Step 2: Open the pull request**

Title: `feat(web): approve a project's plan on one page`

Description:

> A coding agent can now plan a feature over several repositories. Until now you could approve it only in the agent's form or in the terminal, without reading each issue in its place.
>
> This adds the plan's page, `/plans/{id}`. It looks like the project's page, before anything is on GitHub: the issues by step, and "You release maku" where another repository has to wait for a version. Each line has its repository, its workflow and the most it may cost. Open one to read its text or to change its workflow.
>
> One button says everything: **Start 7 issues, up to $35.70**. It files the umbrella issue and the issues, links them, and starts each one when its turn comes. Then you are on the project's page.
>
> - **If it stops halfway**, the page says what is filed and what stopped it. Pressing again files only the rest. Closing the tab loses nothing for 24 hours.
> - **Where you may not start tasks**, the issues are filed and wait. They are not in the amount, and the page says who can start them.
> - **If the plan or an amount changed** since you read it, nothing starts. The page shows the new one.
> - In New task, a plan that goes into a project now opens on this page. Without model prices in the factory, it starts in the form as before.
> - Release it together with the handoff over several repositories, which links to this page.

- [ ] **Step 3: Get ready for the first real use**

**Ask the owner first.** This is what "done" means for phase 4: one real feature goes from a coding agent to `Smana/cloud-native-ref` with one Start. It writes issues and pull requests in real repositories, and spends real money. The owner picks the feature: something small that the platform needs from another repository, in two or three issues. It needs:

- A broker and a factory of this version that run, with model prices (`meter.prices`) and `projects.label` set.
- **One factory for all the repositories.** On 1 January 2027, `Smana/maku`, `Smana/ai-native-ref` and `Smana/cloud-native-ref` all name `gcp-0` in their `.github/maku.yaml`. Look again on the day.
- `releases: "v*"` in the `.github/maku.yaml` of the repository whose version `cloud-native-ref` waits for. `Smana/maku` has it since phase 3's first use. `Smana/ai-native-ref` had none on 1 January 2027.
- A person with a linked GitHub account, who may start tasks in each repository.
- An amount that the owner agreed to beforehand. Two issues on `standard` are $10.20.

- [ ] **Step 4: Hand the feature off**

In the coding agent, in a clone of the first repository, with the feature's own words in place of the brackets:

```text
Hand this to Maku as a new project: [the feature, in two or three sentences].
[Its part] goes in Smana/maku. [Its use in the platform] goes in Smana/cloud-native-ref and waits for it.
Show me the plan. Do not start it.
```

Expected: the plan by step in the agent's answer, with "You release maku" between the two, and a link, "Read each issue, or change its workflow". Nothing is on GitHub yet.

- [ ] **Step 5: Read it on its page, and start it once**

| Do | Expected |
|---|---|
| Open the link | The page has the same steps, amounts and sentences as the agent's answer |
| Read each issue's text | It asks for what the owner wants, with an acceptance check. If not, ask the agent for another plan. This one is dropped by itself after 24 hours |
| Change one workflow, then change it back | Its amount and the button follow each time |
| Look at the button | The amount is at most what the owner agreed to. If not, stop here: nothing is filed |
| Press it once | "… filed", then the project's page. GitHub has one umbrella issue and the issues, each in its repository, and the second is "blocked by" the first |
| Press Back | You do not come back to the plan |
| Merge the first pull request, and release as that repository's guide says | The `cloud-native-ref` issue waits until the version is out and its checks have passed for five minutes. Then it starts by itself |
| Review its pull request | It uses that version. It merges by the rules of `Smana/cloud-native-ref` |
| Look at the amount at the end | What was spent is the sum of the rooms, and no more than the button said |

**To stop it:** before the press, close the page. After it, press **Pause project** on the project's page: running work goes on, and nothing new starts. To end a task that runs, cancel it in its room. To give the feature up, close the umbrella issue and the issues that are left.

- [ ] **Step 6: Write the result down**

In the spec's table of phases, add the date and the project's address to phase 4. Note beside it how many times someone had to act between the Start and the last merge, and for what.

## Deviations and choices

**What the page shows**

- The button and what it does stay at the foot of the window. 20 issues are longer than a screen, and the amount must be in sight while you read. A phone keeps the button alone, and a window under 600 px high pins nothing.
- An issue that this Start leaves says "not in this Start" in place of its amount. Its amount would not be in the total.
- An issue opens on its whole text, with no second scroll inside: what you approve is read whole.
- The texts cannot be changed here. Your coding agent wrote them, and it makes a new plan.
- **Plan first** is a choice beside the workflow, as in New task. The spec names the workflow only.

**The press**

- When another tab is filing the same plan, the page waits and goes on by itself. Most often it is this page's own request, cut on its way.
- After a refusal the page reads the plan again and does not trust what it had. The reason takes the place of the first sentence, which would still promise what did not happen.
- Nothing starts by itself after `plan_changed`, even when only an amount went down.
- The project's page replaces this one in the history.

**New task**

- The form keeps its own Start for a plan without an `approval`. That is a plan outside a project, and every plan of a factory without model prices.
- A workflow's description loses its full stop in the lists of both pages: it stands inside brackets.

**Known limits**

- After you link your GitHub account you open the plan's link again: the link page does not lead back.
- There is no list of plans. A plan is found through the agent's answer, the terminal or New task, for 24 hours.
