// SPDX-License-Identifier: Apache-2.0

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { nav } from "../src/api";
import { choiceLabel, offerTaskRooms, draftKey, forgetTaskPlan, newTaskForm, offerServedRepositories, prefillTaskProject, restoreTaskPlan, setTaskProject } from "../src/newtask";

function jsonResp(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

beforeEach(() => sessionStorage.clear());

describe("a kept draft", () => {
  const field = <T extends HTMLElement>(root: HTMLElement, name: string) => root.querySelector<T>(`[name="${name}"]`)!;
  const type = (root: HTMLElement, value: string) => {
    field<HTMLTextAreaElement>(root, "text").value = value;
    field(root, "text").dispatchEvent(new Event("input"));
  };
  const broker = () => vi.fn(async (url: string) => url === "/api/handoffs" ? jsonResp({ id: "h1", ready: true, repository: "o/r" })
    : url.endsWith("/check") ? jsonResp({ id: "h1", hash: "x", canStart: true, linked: true, repository: "o/r", title: "fix: the link", body: "b" })
    : jsonResp({ issue: 7, url: "https://github.com/o/r/issues/7", repository: "o/r" }));

  it("comes back with its text, repository and project after a reload", () => {
    const get = broker() as unknown as typeof fetch;
    const first = newTaskForm(get, ["o/r"]);
    type(first, "Fix the link");
    field<HTMLSelectElement>(first, "repository").value = "o/r";
    field(first, "repository").dispatchEvent(new Event("change"));
    setTaskProject(first, { id: "k3f7a2qz", title: "SSO" });
    const again = newTaskForm(get); // the served list has not answered yet
    expect(field<HTMLTextAreaElement>(again, "text").value).toBe("Fix the link");
    expect(field<HTMLSelectElement>(again, "repository").value).toBe("o/r");
    expect(again.querySelector(".new-task-project")!.textContent).toContain("Project: SSO");
  });
  it("reads its plan again when the form opens, without planning twice, and goes once the task starts", async () => {
    const get = broker();
    const first = newTaskForm(get as unknown as typeof fetch);
    type(first, "Fix the link");
    first.querySelector("form")!.requestSubmit();
    await vi.waitFor(() => expect(first.querySelector('[data-act="start-task"]')).not.toBeNull());
    get.mockClear();
    const again = newTaskForm(get as unknown as typeof fetch);
    expect(get).not.toHaveBeenCalled(); // a closed form costs no request
    restoreTaskPlan(again);
    const start = await vi.waitFor(() => { const b = again.querySelector<HTMLButtonElement>('[data-act="start-task"]'); expect(b).not.toBeNull(); return b!; });
    expect(get.mock.calls.map((c) => c[0])).not.toContain("/api/handoffs");
    await vi.waitFor(() => expect(again.querySelector<HTMLButtonElement>('[data-act="plan-task"]')!.disabled).toBe(false));
    start.click();
    await vi.waitFor(() => expect(again.textContent).toContain("Filed and started"));
    expect(sessionStorage.getItem(draftKey)).toBeNull();
  });
  it("still knows after a reload that its plan was of another request", async () => {
    const get = broker() as unknown as typeof fetch;
    const first = newTaskForm(get);
    type(first, "Fix the link");
    first.querySelector("form")!.requestSubmit();
    await vi.waitFor(() => expect(first.querySelector('[data-act="start-task"]')).not.toBeNull());
    type(first, "Fix the other link");
    const again = newTaskForm(get);
    restoreTaskPlan(again);
    await vi.waitFor(() => expect(again.querySelector<HTMLButtonElement>('[data-act="start-task"]')?.disabled).toBe(true));
  });
  it("works when the browser refuses storage, and ignores a draft it cannot read", () => {
    const refuses = { getItem: () => { throw new Error("no"); }, setItem: () => { throw new Error("no"); }, removeItem: () => { throw new Error("no"); } } as unknown as Storage;
    type(newTaskForm(fetch, [], refuses), "x");
    sessionStorage.setItem(draftKey, "{");
    expect(field<HTMLTextAreaElement>(newTaskForm(), "text").value).toBe("");
  });
});

describe("newTaskForm", () => {
  it("says what each press is doing, and puts a refused start beside Start", async () => {
    let answer!: (r: Response) => void;
    const get = vi.fn(() => new Promise<Response>((r) => { answer = r; }));
    const root = newTaskForm(get as unknown as typeof fetch);
    root.querySelector("textarea")!.value = "Fix the link";
    const plan = root.querySelector<HTMLButtonElement>('[data-act="plan-task"]')!;
    root.querySelector("form")!.requestSubmit();
    expect([plan.textContent, plan.getAttribute("aria-busy"), plan.disabled]).toEqual(["Planning…", "true", true]);
    const step = async (r: Response) => { const n = get.mock.calls.length; answer(r); await vi.waitFor(() => expect(get.mock.calls.length).toBeGreaterThan(n)); };
    await step(jsonResp({ id: "h1", ready: true, workflow: "standard", repository: "o/r" }));
    answer(jsonResp({ id: "h1", hash: "x", canStart: true, linked: true, repository: "o/r", title: "t", body: "b" }));
    const start = await vi.waitFor(() => { const b = root.querySelector<HTMLButtonElement>('[data-act="start-task"]'); expect(b).not.toBeNull(); return b!; });
    await vi.waitFor(() => expect(plan.textContent).toBe("Plan"));
    start.click();
    expect([start.textContent, start.disabled]).toEqual(["Starting…", true]);
    answer(jsonResp({ message: "The daily budget is spent." }, 409));
    await vi.waitFor(() => expect(start.textContent).toBe("Start"));
    expect(start.nextElementSibling!.textContent).toBe("The daily budget is spent.");
  });
  it("the new task form shows the card before it files", async () => {
    const calls: { url: string; body: Record<string, unknown> }[] = [];
    const hash1 = "sha256:" + "a".repeat(64);
    const hash2 = "sha256:" + "b".repeat(64);

    const get = vi.fn(async (url: string, init?: RequestInit) => {
      const body = init?.body ? (JSON.parse(String(init.body)) as Record<string, unknown>) : {};
      calls.push({ url, body });
      if (url === "/api/handoffs") {
        return jsonResp({
          id: "h1234567890",
          ready: true,
          workflow: "standard",
          budget: 5.1,
          repository: "Smana/maku",
          title: "docs: fix dead install link",
          body: "## What is wrong\nDead link.",
        });
      }
      if (url === "/api/handoffs/h1234567890/check") {
        const wf = typeof body.workflow === "string" ? body.workflow : "standard";
        const outcome = typeof body.outcome === "string" ? body.outcome : "change";
        const careful = wf === "careful";
        return jsonResp({
          id: "h1234567890",
          hash: careful || outcome === "plan-first" ? hash2 : hash1,
          canStart: true,
          linked: true,
          maintainer: true,
          workflow: wf,
          repository: "Smana/maku",
          title: "docs: fix dead install link",
          body: "## What is wrong\nDead link.",
          defaultChoice: {
            name: "standard",
            description: "Default workflow",
            ceilingUSD: 5.1,
            path: ["implementer", "reviewer", "CI", "merge gate"],
          },
          activeChoice: careful
            ? {
                name: "careful",
                description: "Careful multi-file workflow",
                ceilingUSD: 13.6,
                path: ["implementer", "tester", "reviewer", "CI", "merge gate"],
              }
            : {
                name: "standard",
                description: "Default workflow",
                ceilingUSD: 5.1,
                path: ["implementer", "reviewer", "CI", "merge gate"],
              },
          workflowChoices: [
            { name: "standard", description: "Default workflow", ceilingUSD: 5.1, path: ["implementer", "reviewer", "CI", "merge gate"] },
            { name: "careful", description: "Careful multi-file workflow", ceilingUSD: 13.6, path: ["implementer", "tester", "reviewer", "CI", "merge gate"] },
          ],
          plan: {
            repository: "Smana/maku",
            budget: { ceilingUSD: careful ? 13.6 : 5.1 },
            issues: [{
              title: "docs: fix dead install link",
              body: "## What is wrong\nDead link.",
              profile: careful ? "careful" : "",
              outcome,
            }],
          },
        });
      }
      if (url === "/api/handoffs/h1234567890/start") {
        return jsonResp({
          repository: "Smana/maku",
          issue: 42,
          url: "https://github.com/Smana/maku/issues/42",
          labels: ["workflow:careful", "plan-first", "factory/ready"],
          viewer: "dev",
        }, 201);
      }
      return jsonResp({ error: "not_found" }, 404);
    });

    const root = newTaskForm(get as unknown as typeof fetch, ["Smana/maku", "Smana/ai-native-ref"]);
    const textarea = root.querySelector('textarea[name="text"]') as HTMLTextAreaElement;
    const repoSelect = root.querySelector('select[name="repository"]') as HTMLSelectElement;
    const form = root.querySelector("form.new-task-form") as HTMLFormElement;

    expect(textarea.getAttribute("aria-label")).toBe("What should change?");
    expect([...repoSelect.options].map((o) => o.value)).toEqual(["", "smana/ai-native-ref", "smana/maku"]);

    textarea.value = "fix the dead install link";
    repoSelect.value = "smana/maku";
    form.dispatchEvent(new Event("submit", { cancelable: true }));

    await vi.waitFor(() => expect(root.querySelector(".workflow-card")).not.toBeNull());
    // Nothing has been filed yet: only plan and check were called.
    expect(calls.map((c) => c.url)).toEqual([
      "/api/handoffs",
      "/api/handoffs/h1234567890/check",
    ]);

    const card = root.querySelector(".workflow-card")!;
    expect(card.textContent).toContain("a pull request");
    expect(card.textContent).toContain("standard · this repository's default");
    expect(card.textContent).toContain("implementer → reviewer → CI → merge gate");
    expect(card.textContent).toContain("up to $5.10");
    expect(root.querySelector(".new-task-title")?.textContent).toBe("docs: fix dead install link");
    expect(root.querySelector(".new-task-body")?.textContent).toContain("Dead link.");

    // Maintainer gets a described workflow select and Plan first checkbox.
    const wfSelect = root.querySelector('select[name="workflow"]') as HTMLSelectElement;
    expect(wfSelect).not.toBeNull();
    expect(wfSelect.options[1].textContent).toContain("careful");
    expect(wfSelect.options[1].textContent).toContain("Careful multi-file workflow");
    expect(wfSelect.options[1].textContent).toContain("up to $13.60");
    expect(choiceLabel({ name: "careful", description: "Planned first, judged before review. For wide or unclear tasks.", ceilingUSD: 13.6 }, false, 1))
      .toBe("careful (Planned first, judged before review. For wide or unclear tasks, up to $13.60)");

    // Toggle Plan first -> re-checks with outcome: "plan-first".
    const planFirst = root.querySelector('input[name="planFirst"]') as HTMLInputElement;
    expect(planFirst.checked).toBe(false);
    planFirst.checked = true;
    planFirst.dispatchEvent(new Event("change"));
    await vi.waitFor(() => expect(root.querySelector(".workflow-card")?.textContent).toContain("a plan to approve, then a pull request"));

    // Clicking Start now files the issue through POST /api/handoffs/{id}/start.
    const startBtn = root.querySelector('button[data-act="start-task"]') as HTMLButtonElement;
    expect(startBtn).not.toBeNull();
    startBtn.click();
    await vi.waitFor(() => expect(root.querySelector(".new-task-filed")?.textContent).toContain("#42"));
    expect(calls.at(-1)?.url).toBe("/api/handoffs/h1234567890/start");
  });

  it("a viewer with no GitHub link cannot start", async () => {
    const calls: string[] = [];
    const get = vi.fn(async (url: string) => {
      calls.push(url);
      if (url === "/api/handoffs") {
        return jsonResp({
          id: "h-unlinked",
          ready: true,
          workflow: "standard",
          budget: 2.0,
          repository: "Smana/maku",
          title: "docs: fix typo",
          body: "## What is wrong\nTypo.",
        });
      }
      if (url === "/api/handoffs/h-unlinked/check") {
        return jsonResp({
          id: "h-unlinked",
          hash: "sha256:" + "c".repeat(64),
          canStart: false,
          canStartWhy: "not_linked",
          linked: false,
          workflow: "standard",
          repository: "Smana/maku",
          title: "docs: fix typo",
          body: "## What is wrong\nTypo.",
          plan: {
            repository: "Smana/maku",
            budget: { ceilingUSD: 2.0 },
            issues: [{ title: "docs: fix typo", body: "## What is wrong\nTypo." }],
          },
        });
      }
      return jsonResp({ error: "not_found" }, 404);
    });

    const root = newTaskForm(get as unknown as typeof fetch, ["Smana/maku"]);
    (root.querySelector('textarea[name="text"]') as HTMLTextAreaElement).value = "fix typo";
    (root.querySelector("form.new-task-form") as HTMLFormElement).dispatchEvent(new Event("submit", { cancelable: true }));

    await vi.waitFor(() => expect(root.querySelector(".new-task-link-notice")).not.toBeNull());
    expect(root.textContent).toContain("Link your GitHub account");
    expect(root.querySelector('a[href="/link/github"]')).not.toBeNull();
    expect(root.querySelector('button[data-act="start-task"]')).toBeNull();
    expect(calls).not.toContain("/api/handoffs/h-unlinked/start");
  });

  it("shows the planner's one question and continues once answered", async () => {
    let step = 0;
    const get = vi.fn(async (url: string) => {
      if (url === "/api/handoffs") {
        step++;
        if (step === 1) {
          return jsonResp({
            id: "h-question",
            ready: false,
            question: { text: "Which install URL?", recommended: "https://example.test/install" },
            repository: "Smana/maku",
            title: "docs: fix install link",
            body: "## What is wrong\nBroken link.",
          });
        }
        return jsonResp({ id: "h-question", ready: true });
      }
      if (url === "/api/handoffs/h-question/check") {
        return jsonResp({
          id: "h-question",
          hash: "sha256:" + "d".repeat(64),
          canStart: true,
          linked: true,
          workflow: "standard",
          repository: "Smana/maku",
          title: "docs: fix install link",
          body: "## What is wrong\nBroken link.",
          plan: {
            repository: "Smana/maku",
            budget: { ceilingUSD: 2.0 },
            issues: [{ title: "docs: fix install link", body: "## What is wrong\nBroken link." }],
          },
        });
      }
      return jsonResp({}, 404);
    });

    const root = newTaskForm(get as unknown as typeof fetch, ["Smana/maku"]);
    (root.querySelector('textarea[name="text"]') as HTMLTextAreaElement).value = "install link is broken";
    (root.querySelector("form.new-task-form") as HTMLFormElement).dispatchEvent(new Event("submit", { cancelable: true }));

    await vi.waitFor(() => expect(root.querySelector(".new-task-question")).not.toBeNull());
    expect(root.querySelector(".new-task-q-text")?.textContent).toBe("Which install URL?");
    // Under it, the issue drafted so far: the repository Maku chose, and the text a click away.
    expect(root.querySelector(".new-task-repo")?.textContent).toBe("Smana/maku");
    expect(root.querySelector("details.new-task-draft:not([open]) pre")?.textContent).toContain("Broken link.");
    expect(root.querySelector('button[data-act="start-task"]')).toBeNull();

    (root.querySelector('button[data-act="accept-rest"]') as HTMLButtonElement).click();
    await vi.waitFor(() => expect(root.querySelector('button[data-act="start-task"]')).not.toBeNull());
  });

  it("previews every slice and links every filed issue under wholePlans", async () => {
    const hash = "sha256:" + "e".repeat(64);
    const get = vi.fn(async (url: string) => {
      if (url === "/api/handoffs") {
        return jsonResp({ id: "h-multi", ready: true, workflow: "standard", budget: 6.0 });
      }
      if (url === "/api/handoffs/h-multi/check") {
        return jsonResp({
          id: "h-multi",
          hash,
          canStart: true,
          linked: true,
          maintainer: true,
          workflow: "standard",
          wholePlans: true,
          repository: "Smana/maku",
          title: "intake: slice 1",
          body: "## Goal\nFirst slice.",
          issues: [
            { index: 1, title: "intake: slice 1", body: "## Goal\nFirst slice." },
            { index: 2, title: "intake: slice 2", body: "## Goal\nSecond slice.", dependsOn: [1] },
          ],
          plan: {
            repository: "Smana/maku",
            budget: { ceilingUSD: 6.0 },
            issues: [
              { title: "intake: slice 1", body: "## Goal\nFirst slice." },
              { title: "intake: slice 2", body: "## Goal\nSecond slice." },
            ],
          },
        });
      }
      if (url === "/api/handoffs/h-multi/start") {
        return jsonResp({
          repository: "Smana/maku",
          issue: 101,
          url: "https://github.com/Smana/maku/issues/101",
          labels: ["factory/ready"],
          viewer: "dev",
          issues: [
            { index: 1, issue: 101, url: "https://github.com/Smana/maku/issues/101", labels: ["factory/ready"] },
            { index: 2, issue: 102, url: "https://github.com/Smana/maku/issues/102", labels: ["factory/ready"] },
          ],
        }, 201);
      }
      return jsonResp({}, 404);
    });

    const root = newTaskForm(get as unknown as typeof fetch, ["Smana/maku"]);
    (root.querySelector('textarea[name="text"]') as HTMLTextAreaElement).value = "implement two slices";
    (root.querySelector("form.new-task-form") as HTMLFormElement).dispatchEvent(new Event("submit", { cancelable: true }));

    await vi.waitFor(() => expect(root.querySelectorAll(".new-task-draft").length).toBe(2));

    const startBtn = root.querySelector('button[data-act="start-task"]') as HTMLButtonElement;
    expect(startBtn.textContent).toBe("Start all 2");
    startBtn.click();

    await vi.waitFor(() => expect(root.querySelector(".new-task-filed")).not.toBeNull());
    const filed = root.querySelector(".new-task-filed")!;
    expect(filed.textContent).toContain("#101");
    expect(filed.textContent).toContain("#102");
    expect(filed.querySelectorAll("a").length).toBe(2);
  });
});

describe("a plan, before it starts", () => {
  const after = [[], [1], [1], [2, 3]];
  // planned is the form with a plan of count issues on screen. Its budget is the default workflow's, whichever one runs.
  const planned = async (count: number, over: Record<string, unknown> = {}) => {
    const issues = after.slice(0, count).map((dependsOn, i) => ({ index: i + 1, title: `api: part ${i + 1}`, body: `## Goal\nPart ${i + 1}.`, dependsOn }));
    const get = async (url: string) => url === "/api/handoffs" ? jsonResp({ id: "h1", ready: true }) : jsonResp({
      id: "h1", hash: "sha256:" + "a".repeat(64), canStart: true, linked: true, maintainer: true, wholePlans: true, repository: "acme/api",
      title: issues[0].title, body: issues[0].body, issues, plan: { repository: "acme/api", budget: { ceilingUSD: 5.1 * count }, issues }, ...over });
    const root = newTaskForm(get as unknown as typeof fetch);
    root.querySelector("textarea")!.value = "Tenants sign in with their own identity provider";
    root.querySelector("form")!.requestSubmit();
    await vi.waitFor(() => expect(root.querySelector(".workflow-card")).not.toBeNull());
    return root;
  };
  const words = (root: HTMLElement, selector: string) => [...root.querySelectorAll(selector)].map((e) => e.textContent);

  const standard = { name: "standard", ceilingUSD: 5.1 }, careful = { name: "careful", ceilingUSD: 13.6 };
  it.each<[string, number, object | undefined, string]>([
    ["one issue", 1, standard, "up to $5.10"],
    ["one issue that may step up", 1, { ...standard, stepUpCeilingUSD: 13.6 }, "up to $5.10 \u00b7 up to $13.60 if it steps up"],
    ["four issues", 4, standard, "up to $5.10 each, $20.40 in all"],
    ["four issues that may step up", 4, { ...standard, stepUpCeilingUSD: 13.6 }, "up to $5.10 each, $20.40 in all \u00b7 up to $13.60 each, $54.40 in all if they step up"],
    ["four issues on another workflow than the default", 4, careful, "up to $13.60 each, $54.40 in all"],
    ["four issues when the factory did not answer", 4, undefined, "up to $20.40 in all"],
  ])("says what it may spend: %s", async (_, count, activeChoice, want) => {
    const workflow = (activeChoice as { name?: string } | undefined)?.name;
    expect(words(await planned(count, { activeChoice, workflow }), ".workflow-row").at(-1)).toBe(`Cost${want}`);
  });

  it("says for each workflow what the four issues may spend", async () => {
    const root = await planned(4, { workflow: "standard", defaultChoice: standard, activeChoice: standard, workflowChoices: [standard, careful] });
    expect(words(root, 'select[name="workflow"] option')).toEqual(["standard (default, up to $5.10 each, $20.40 in all)", "careful (up to $13.60 each, $54.40 in all)"]);
  });

  it("says where it files, how many issues, and what each one starts after", async () => {
    const root = await planned(4);
    expect(words(root, ".new-task-repo")).toEqual(["acme/api"]);
    expect(words(root, ".new-task-slice-summary")).toEqual(["Maku files 4 issues. Each one starts when the ones it waits for have merged."]);
    expect(words(root, ".new-task-slice-meta")).toEqual(["1 of 4", "2 of 4 \u00b7 starts after 1", "3 of 4 \u00b7 starts after 1", "4 of 4 \u00b7 starts after 2 and 3"]);
  });

  it("names a filed issue by its number", async () => {
    const root = await planned(4, { filed: [101, 102].map((n) => ({ index: n - 100, issue: n, url: `https://github.com/acme/api/issues/${n}` })) });
    expect(words(root, ".new-task-slice-meta")).toEqual(["3 of 4 \u00b7 starts after #101", "4 of 4 \u00b7 starts after #102 and 3"]);
  });

  it("says neither an order nor a number of issues for one", async () => {
    const root = await planned(1);
    expect([words(root, ".new-task-repo"), words(root, ".new-task-slice-summary"), words(root, ".new-task-slice-meta")]).toEqual([["acme/api"], [], []]);
  });

  // On a phone, four texts put the workflow and Start three screens down.
  const texts = (root: HTMLElement) => [...root.querySelectorAll<HTMLDetailsElement>("details.new-task-draft")];
  it.each<[string, number]>([["one issue", 1], ["four issues", 4]])("shows the titles of %s, then the workflow and Start, each text a click away", async (_, count) => {
    const root = await planned(count, { defaultChoice: standard, activeChoice: standard, workflowChoices: [standard, careful] });
    expect(texts(root).map((d) => [d.querySelector("summary > h3")!.textContent, d.open])).toEqual(after.slice(0, count).map((_, i) => [`api: part ${i + 1}`, false]));
    expect([...root.querySelector(".new-task-preview")!.children].slice(-4).map((part) => part.className)).toEqual(["new-task-issues", "new-task-options", "new-task-stale", "new-task-actions"]);
    texts(root).at(-1)!.querySelector("summary")!.click();
    expect(texts(root).map((d) => d.open)).toEqual(after.slice(0, count).map((_, i) => i === count - 1));
    expect(texts(root).at(-1)!.querySelector("pre")!.textContent).toBe(`## Goal\nPart ${count}.`);
  });

  it("keeps the texts someone opened when they pick another workflow", async () => {
    const root = await planned(4, { defaultChoice: standard, activeChoice: standard, workflowChoices: [standard, careful] });
    texts(root)[1].open = true;
    const workflow = root.querySelector<HTMLSelectElement>('select[name="workflow"]')!;
    workflow.value = "careful";
    workflow.dispatchEvent(new Event("change"));
    await vi.waitFor(() => expect(workflow.isConnected).toBe(false));
    expect(texts(root).map((d) => d.open)).toEqual([false, true, false, false]);
  });

  it("keys draft folds by slice index so identical titles do not collide", async () => {
    const issues = [
      { index: 1, title: "api: shared title", body: "## Goal\nFirst." },
      { index: 2, title: "api: shared title", body: "## Goal\nSecond.", dependsOn: [1] },
    ];
    const root = await planned(2, { issues, defaultChoice: standard, activeChoice: standard, workflowChoices: [standard, careful] });
    expect(texts(root).map((d) => d.dataset.keep)).toEqual(["draft:1", "draft:2"]);
    texts(root)[1].open = true;
    const workflow = root.querySelector<HTMLSelectElement>('select[name="workflow"]')!;
    workflow.value = "careful";
    workflow.dispatchEvent(new Event("change"));
    await vi.waitFor(() => expect(workflow.isConnected).toBe(false));
    expect(texts(root).map((d) => d.open)).toEqual([false, true]);
  });
});

describe("a plan is filed once", () => {
  const filedAs = (n: number) => ({ index: n - 100, issue: n, url: `https://github.com/acme/web/issues/${n}` });
  const issues = [1, 2, 3].map((n) => ({ index: n, title: `web: slice ${n}`, body: `## Goal\nPart ${n}.`, dependsOn: n > 1 ? [n - 1] : [] }));
  // broker keeps what is filed; start answers once per press, in order.
  const broker = (filed: number[], ...starts: { status: number; body: unknown; filed: number[] }[]) =>
    vi.fn(async (url: string) => {
      if (url === "/api/handoffs") return jsonResp({ id: "h1", ready: true, repository: "acme/web" });
      if (url === "/api/handoffs/h1/check") {
        return jsonResp({
          id: "h1", hash: "sha256:" + "a".repeat(64), canStart: true, linked: true, maintainer: true, workflow: "standard",
          repository: "acme/web", wholePlans: true, issues, filed: filed.map(filedAs),
          workflowChoices: [{ name: "standard" }, { name: "careful" }], defaultChoice: { name: "standard" },
          plan: { repository: "acme/web", budget: { ceilingUSD: 15.3 }, issues },
        });
      }
      const next = starts.shift();
      if (url !== "/api/handoffs/h1/start" || !next) return jsonResp({ error: "not_found" }, 404);
      filed = next.filed;
      return jsonResp(next.body, next.status);
    });
  const planned = async (get: ReturnType<typeof broker>) => {
    const root = newTaskForm(get as unknown as typeof fetch, ["acme/web"]);
    document.body.replaceChildren(root);
    (root.querySelector('textarea[name="text"]') as HTMLTextAreaElement).value = "three slices";
    (root.querySelector("form.new-task-form") as HTMLFormElement).dispatchEvent(new Event("submit", { cancelable: true }));
    await vi.waitFor(() => expect(root.querySelector(".workflow-card")).not.toBeNull());
    return root;
  };
  const start = (root: HTMLElement) => root.querySelector('button[data-act="start-task"]') as HTMLButtonElement | null;

  it("says what is filed after a start GitHub stopped, and files the rest", async () => {
    const root = await planned(broker([],
      { status: 503, filed: [101, 102], body: { error: "start_failed", message: "2 of 3 issues are filed: #101 and #102. GitHub did not take the next one. Start again to file the rest." } },
      { status: 201, filed: [101, 102, 103], body: { repository: "acme/web", issue: 101, url: filedAs(101).url, viewer: "dev", issues: [101, 102, 103].map(filedAs) } },
    ));
    expect(start(root)?.textContent).toBe("Start all 3");
    expect(root.querySelector(".new-task-filed")).toBeNull();
    start(root)!.click();

    await vi.waitFor(() => expect(start(root)?.textContent).toBe("File the rest"));
    const filed = root.querySelector(".new-task-filed")!;
    expect(filed.textContent).toBe("2 of 3 issues are filed: #101 ↗ and #102 ↗.");
    expect([...filed.querySelectorAll("a")].map((a) => a.getAttribute("href"))).toEqual([filedAs(101).url, filedAs(102).url]);
    // The links above say which: the sentence beside the button does not say it again.
    expect(root.querySelector(".notice")?.textContent).toBe("GitHub did not take the next issue.");
    expect(start(root)!.nextElementSibling?.className).toBe("notice");
    expect(document.activeElement).toBe(start(root));
    expect([...root.querySelectorAll(".new-task-draft h3")].map((h) => h.textContent)).toEqual(["web: slice 3"]);
    expect(root.querySelector(".new-task-options")).toBeNull(); // a plan with a filed issue does not change

    start(root)!.click();
    await vi.waitFor(() => expect(start(root)).toBeNull());
    expect(root.querySelector(".new-task-filed")?.textContent).toBe("Filed and started #101 ↗, #102 ↗, #103 ↗ on acme/web.");
  });

  it("shows a filed plan's issues, and no Start", async () => {
    const root = await planned(broker([101, 102, 103]));
    expect(root.querySelector(".new-task-filed")?.textContent).toBe("This plan is filed: #101 ↗, #102 ↗ and #103 ↗.");
    expect(start(root)).toBeNull();
    expect(root.querySelector(".new-task-draft")).toBeNull();
    expect(root.querySelector(".new-task-options")).toBeNull();
  });

  it("keeps the broker's own sentence for any other refusal", async () => {
    const message = "This plan is already being started. Open it again in a moment.";
    const root = await planned(broker([], { status: 409, filed: [101], body: { error: "start_running", message } }));
    start(root)!.click();
    await vi.waitFor(() => expect(root.querySelector(".new-task-filed")?.textContent).toBe("1 of 3 issues is filed: #101 ↗."));
    expect(root.querySelector(".notice")?.textContent).toBe(message);
  });

  it("does not call an issue an earlier start filed unlinked", async () => {
    const project = { id: "k3f7a2qz", title: "SSO", url: "https://github.com/acme/platform/issues/412", repository: "acme/platform", issue: 412 };
    const root = await planned(broker([101], { status: 201, filed: [101, 102, 103], body: {
      repository: "acme/web", issue: 101, url: filedAs(101).url, viewer: "dev", project,
      issues: [filedAs(101), { ...filedAs(102), link: "linked" }, { ...filedAs(103), link: "linked" }],
    } }));
    start(root)!.click();
    await vi.waitFor(() => expect(root.querySelector(".new-task-filed-project")?.textContent).toBe("Filed under the project SSO ↗."));
  });
});

describe("newTaskForm repository picker", () => {
  it("offers every served repository, beside the rooms' ones", async () => {
    const get = vi.fn(async (url: string) => {
      if (url === "/api/handoffs/repositories") {
        return jsonResp({ repositories: ["acme/api", "smana/maku"] });
      }
      return jsonResp({}, 404);
    });
    const root = newTaskForm(get as unknown as typeof fetch, ["Smana/maku"]);
    await offerServedRepositories(root, get as unknown as typeof fetch);
    await vi.waitFor(() => {
      const opts = [...root.querySelectorAll('select[name="repository"] option')].map((o) => (o as HTMLOptionElement).value);
      expect(opts).toEqual(["", "acme/api", "smana/maku"]);
    });
  });

  it("keeps the rooms' repositories when the list cannot be read", async () => {
    const get = vi.fn(async () => jsonResp({}, 503));
    const root = newTaskForm(get as unknown as typeof fetch, ["Smana/maku"]);
    await offerServedRepositories(root, get as unknown as typeof fetch);
    const opts = [...root.querySelectorAll('select[name="repository"] option')].map((o) => (o as HTMLOptionElement).value);
    expect(opts).toEqual(["", "smana/maku"]);
  });

  // #877: a room, the served list and ?repo= each spell an owner their own way; the picker shows
  // one spelling, lower case, and a repository once.
  it("lists a repository once, in lower case, however its sources spell it", async () => {
    const get = vi.fn(async (url: string) =>
      url === "/api/handoffs/repositories"
        ? jsonResp({ repositories: ["smana/image-gallery", "Smana/runlore"] })
        : jsonResp({}, 404));
    const root = newTaskForm(get as unknown as typeof fetch, ["Smana/image-gallery", "smana/runlore-kb", "Smana/runlore"]);
    await offerServedRepositories(root, get as unknown as typeof fetch);
    const values = () => [...root.querySelectorAll<HTMLOptionElement>('select[name="repository"] option')].map((o) => o.value);
    await vi.waitFor(() => expect(values()).toEqual(["", "smana/image-gallery", "smana/runlore", "smana/runlore-kb"]));
  });

  it("keeps the chosen repository selected when the served list spells it in another case", async () => {
    const get = vi.fn(async (url: string) =>
      url === "/api/handoffs/repositories" ? jsonResp({ repositories: ["SMANA/IMAGE-GALLERY"] }) : jsonResp({}, 404));
    const root = newTaskForm(get as unknown as typeof fetch, ["Smana/image-gallery"]);
    const select = root.querySelector<HTMLSelectElement>('select[name="repository"]')!;
    select.value = "smana/image-gallery";
    await offerServedRepositories(root, get as unknown as typeof fetch);
    await vi.waitFor(() => {
      const opts = [...root.querySelectorAll<HTMLOptionElement>('select[name="repository"] option')].map((o) => o.value);
      expect(opts).toEqual(["", "smana/image-gallery"]);
    });
    expect(select.value).toBe("smana/image-gallery");
  });
});

describe("New task into a project", () => {
  const project = { id: "k3f7a2qz", title: "<b>SSO</b> for tenants", url: "https://github.com/acme/platform/issues/412", repository: "acme/platform", issue: 412 };
  const checked = (extra: Record<string, unknown> = {}) => ({
    id: "h1", hash: "sha256:" + "a".repeat(64), canStart: true, linked: true, workflow: "standard",
    repository: "acme/web", title: "docs: fix dead install link", body: "## What is wrong\nDead link.",
    plan: { repository: "acme/web", budget: { ceilingUSD: 5.1 }, issues: [{ title: "docs: fix dead install link", body: "## What is wrong\nDead link." }] },
    ...extra,
  });
  // broker answers the three handoff routes; start is what POST /api/handoffs/h1/start returns.
  const broker = (calls: { url: string; body: Record<string, unknown> }[], check: unknown, start: unknown) =>
    vi.fn(async (url: string, init?: RequestInit) => {
      calls.push({ url, body: init?.body ? (JSON.parse(String(init.body)) as Record<string, unknown>) : {} });
      if (url === "/api/handoffs") return jsonResp({ id: "h1", ready: true, workflow: "standard", repository: "acme/web", project });
      if (url === "/api/handoffs/h1/check") return jsonResp(check);
      if (url === "/api/handoffs/h1/start") return jsonResp(start, 201);
      return jsonResp({ error: "not_found" }, 404);
    });
  const plan = async (root: HTMLElement) => {
    (root.querySelector('textarea[name="text"]') as HTMLTextAreaElement).value = "fix the dead install link";
    (root.querySelector("form.new-task-form") as HTMLFormElement).dispatchEvent(new Event("submit", { cancelable: true }));
    await vi.waitFor(() => expect(root.querySelector(".workflow-card")).not.toBeNull());
  };

  it("shows the project read-only, sends it with the plan and says where the issue is filed", async () => {
    const calls: { url: string; body: Record<string, unknown> }[] = [];
    const get = broker(calls, checked({ project }),
      { repository: "acme/web", issue: 42, url: "https://github.com/acme/web/issues/42", viewer: "dev", link: "linked", project });
    const root = newTaskForm(get as unknown as typeof fetch);
    const line = root.querySelector(".new-task-project") as HTMLElement;
    expect(line.hidden).toBe(true);
    expect(root.querySelector('select[name="project"], input[name="project"]')).toBeNull(); // no picker

    setTaskProject(root, { id: project.id, title: project.title });
    expect(line.hidden).toBe(false);
    expect(line.textContent).toContain("Project: <b>SSO</b> for tenants"); // GitHub's text, as text
    expect(line.querySelector("b")).toBeNull();

    await plan(root);
    expect(calls[0]).toEqual({ url: "/api/handoffs", body: { text: "fix the dead install link", project: "k3f7a2qz" } });
    expect(root.querySelector(".new-task-project-note")?.textContent).toBe("The issue will be filed under the project <b>SSO</b> for tenants.");

    (root.querySelector('button[data-act="start-task"]') as HTMLButtonElement).click();
    await vi.waitFor(() => expect(root.querySelector(".new-task-filed")?.textContent).toContain("#42"));
    const note = root.querySelector(".new-task-filed-project") as HTMLElement;
    expect(note.textContent).toBe("Filed under the project <b>SSO</b> for tenants ↗.");
    expect(note.querySelector("a")?.getAttribute("href")).toBe("https://github.com/acme/platform/issues/412");
    expect(note.querySelector("b")).toBeNull();
  });

  it("names the issues of a whole plan that were not linked, and where to add them by hand", async () => {
    const calls: { url: string; body: Record<string, unknown> }[] = [];
    const issues = [
      { index: 1, title: "web: slice 1", body: "## Goal\nOne." },
      { index: 2, title: "web: slice 2", body: "## Goal\nTwo.", dependsOn: [1] },
    ];
    const get = broker(calls, checked({ project, wholePlans: true, issues }), {
      repository: "acme/web", issue: 42, url: "https://github.com/acme/web/issues/42", viewer: "dev", link: "linked", project,
      issues: [
        { index: 1, issue: 42, url: "https://github.com/acme/web/issues/42", link: "linked" },
        { index: 2, issue: 43, url: "https://github.com/acme/web/issues/43", link: "project_link_failed" },
      ],
    });
    const root = newTaskForm(get as unknown as typeof fetch);
    setTaskProject(root, { id: project.id, title: project.title });
    await plan(root);
    expect(root.querySelector(".new-task-project-note")?.textContent).toBe("Each issue will be filed under the project <b>SSO</b> for tenants.");
    (root.querySelector('button[data-act="start-task"]') as HTMLButtonElement).click();
    await vi.waitFor(() => expect(root.querySelector(".new-task-filed-project")).not.toBeNull());
    const note = root.querySelector(".new-task-filed-project") as HTMLElement;
    expect(note.textContent).toBe("Not linked under the project: #43 ↗. Add it as a sub-issue of <b>SSO</b> for tenants ↗ on GitHub.");
    expect([...note.querySelectorAll("a")].map((a) => a.getAttribute("href"))).toEqual([
      "https://github.com/acme/web/issues/43", "https://github.com/acme/platform/issues/412"]);
  });

  // A plan in a project has its own page, except in a factory with no model prices: the tests above.
  it("leaves a plan that has a page of its own to that page", async () => {
    const went = vi.spyOn(nav, "go").mockImplementation(() => {});
    const calls: { url: string; body: Record<string, unknown> }[] = [];
    const get = broker(calls, checked({ project, approval: { label: "Start 1 issue, up to $5.10" } }), undefined) as unknown as typeof fetch;
    const root = newTaskForm(get);
    setTaskProject(root, { id: project.id, title: project.title });
    root.querySelector("textarea")!.value = "fix the dead install link";
    root.querySelector("form")!.requestSubmit();
    await vi.waitFor(() => expect(went.mock.calls).toEqual([["/plans/h1"]]));
    expect(root.querySelector(".workflow-card, [data-act='start-task']")).toBeNull(); // it is started there

    const again = newTaskForm(get);
    restoreTaskPlan(again);
    await vi.waitFor(() => expect(again.querySelector(".new-task-filed")?.textContent).toBe("The plan is ready. Read it, then start it"));
    expect(again.querySelector(".new-task-filed a")?.getAttribute("href")).toBe("/plans/h1");
    expect(went).toHaveBeenCalledTimes(1); // who came back stays here
    const text = again.querySelector("textarea")!, stale = again.querySelector<HTMLElement>(".new-task-stale")!;
    expect([text.value, stale.hidden]).toEqual(["fix the dead install link", true]);
    text.value = "fix every link";
    text.dispatchEvent(new Event("input"));
    expect(stale.hidden).toBe(false);
    went.mockRestore();
  });

  it("drops a draft once its plan is started on the plan's page, and no other", () => {
    const draft = JSON.stringify({ text: "fix the dead install link", plan: "h1" });
    sessionStorage.setItem(draftKey, draft);
    forgetTaskPlan("h2");
    expect(sessionStorage.getItem(draftKey)).toBe(draft);
    forgetTaskPlan("h1");
    expect(sessionStorage.getItem(draftKey)).toBeNull();
  });

  it("Remove drops the project, and the plan is sent without it", async () => {
    const calls: { url: string; body: Record<string, unknown> }[] = [];
    const get = broker(calls, checked(), { repository: "acme/web", issue: 42, url: "https://github.com/acme/web/issues/42" });
    const root = newTaskForm(get as unknown as typeof fetch);
    setTaskProject(root, { id: project.id, title: project.title });
    const remove = root.querySelector('button[data-act="remove-project"]') as HTMLButtonElement;
    expect(remove.type).toBe("button"); // never the form's submit
    remove.click();
    expect((root.querySelector(".new-task-project") as HTMLElement).hidden).toBe(true);
    await plan(root);
    expect(calls[0].body).toEqual({ text: "fix the dead install link" });
    expect(root.querySelector(".new-task-project-note")).toBeNull();
  });

  it("shows the broker's refusal of a project as any refusal, with no probe of its own", async () => {
    for (const [status, error, message] of [
      [409, "project_closed", "project_closed: the project's umbrella issue is closed; reopen it on GitHub, or hand off without project"],
      [403, "project_read_only", "project_read_only: you can see this project but cannot add to it: you need write access to acme/platform"],
    ] as const) {
      const get = vi.fn(async () => jsonResp({ error, message }, status));
      const root = newTaskForm(get as unknown as typeof fetch);
      setTaskProject(root, { id: project.id, title: project.title });
      (root.querySelector('textarea[name="text"]') as HTMLTextAreaElement).value = "fix the dead install link";
      (root.querySelector("form.new-task-form") as HTMLFormElement).dispatchEvent(new Event("submit", { cancelable: true }));
      await vi.waitFor(() => expect(root.querySelector(".notice")?.textContent).toBe(message));
      expect(get).toHaveBeenCalledTimes(1); // the plan request alone: nothing asks what the viewer may write
      expect((root.querySelector(".new-task-project") as HTMLElement).hidden).toBe(false); // Remove is still one click away
    }
  });

  it("prefills an open project the viewer may read, and says so when it cannot", async () => {
    const open = vi.fn(async (url: string) => (url === "/api/projects/k3f7a2qz" ? jsonResp({ ...project, state: "open" }) : jsonResp({}, 404)));
    const root = newTaskForm(open as unknown as typeof fetch);
    await prefillTaskProject(root, "k3f7a2qz", open as unknown as typeof fetch);
    expect(root.querySelector(".new-task-project")?.textContent).toContain("Project: <b>SSO</b> for tenants");

    for (const [name, get] of Object.entries({
      "a project that is gone": vi.fn(async () => jsonResp({ error: "no such project" }, 404)),
      "a closed project": vi.fn(async () => jsonResp({ ...project, state: "closed" })),
    })) {
      const form = newTaskForm(get as unknown as typeof fetch);
      await prefillTaskProject(form, "k3f7a2qz", get as unknown as typeof fetch);
      expect((form.querySelector(".new-task-project") as HTMLElement).hidden, name).toBe(true);
      expect(form.querySelector(".notice")?.textContent, name).toBe("That project is closed, or you cannot read it: this task will be filed under no project.");
    }

    const never = vi.fn(async () => jsonResp({}));
    const form = newTaskForm(never as unknown as typeof fetch);
    await prefillTaskProject(form, "../etc", never as unknown as typeof fetch);
    expect(never).not.toHaveBeenCalled(); // an id that is none asks nothing
  });

  it("pre-selects the project's repository (lowercased) when on Auto and preserves it across offerServedRepositories", async () => {
    const get = vi.fn(async (url: string) => {
      if (url === "/api/projects/lu5ell45") {
        return jsonResp({ id: "lu5ell45", title: "Project test: v0.68 verification", state: "open", repository: "Smana/maku-agent-ready-demo" });
      }
      if (url === "/api/handoffs/repositories") {
        return jsonResp({ repositories: ["Smana/maku", "Smana/maku-agent-ready-demo"] });
      }
      return jsonResp({}, 404);
    });
    const root = newTaskForm(get as unknown as typeof fetch);
    const select = root.querySelector<HTMLSelectElement>('select[name="repository"]')!;
    expect(select.value).toBe("");

    await prefillTaskProject(root, "lu5ell45", get as unknown as typeof fetch);
    expect(select.value).toBe("smana/maku-agent-ready-demo");
    expect([...select.options].map((o) => o.value)).toEqual(["", "smana/maku-agent-ready-demo"]);
    expect(JSON.parse(sessionStorage.getItem(draftKey) ?? "{}")).toMatchObject({
      repository: "smana/maku-agent-ready-demo",
      project: { id: "lu5ell45", title: "Project test: v0.68 verification" },
    });

    await offerServedRepositories(root, get as unknown as typeof fetch);
    expect(select.value).toBe("smana/maku-agent-ready-demo");
    expect([...select.options].map((o) => o.value)).toEqual(["", "smana/maku", "smana/maku-agent-ready-demo"]);
  });

  it("does not overwrite an already-selected repository when prefilling a project", async () => {
    const get = vi.fn(async (url: string) =>
      url === "/api/projects/lu5ell45"
        ? jsonResp({ id: "lu5ell45", title: "Project test", state: "open", repository: "Smana/maku-agent-ready-demo" })
        : jsonResp({}, 404));
    const root = newTaskForm(get as unknown as typeof fetch, ["Smana/maku"]);
    const select = root.querySelector<HTMLSelectElement>('select[name="repository"]')!;
    select.value = "smana/maku";
    select.dispatchEvent(new Event("change"));

    await prefillTaskProject(root, "lu5ell45", get as unknown as typeof fetch);
    expect(select.value).toBe("smana/maku");
    expect(root.querySelector(".new-task-project")?.textContent).toContain("Project: Project test");
  });
});

describe("friendly planner_invalid error message", () => {
  const friendly = "Maku couldn't shape a valid plan for this request. Try rephrasing, pick a repository, or click Plan again.";
  const rawContract = "the plan is not the shape the contract asks for (gaps[0].id: no issue body has a [NEEDS CLARIFICATION: g1 <question>] marker; add it in its section, or remove the gap if nothing needs asking); ask again";

  it("replaces planner_invalid contract diagnostics on POST /api/handoffs with friendly retry copy", async () => {
    const get = vi.fn(async () => jsonResp({ error: "planner_invalid", message: rawContract }, 400));
    const root = newTaskForm(get as unknown as typeof fetch);
    root.querySelector<HTMLTextAreaElement>('textarea[name="text"]')!.value = "add dark mode";
    root.querySelector<HTMLFormElement>("form.new-task-form")!.requestSubmit();

    await vi.waitFor(() => expect(root.querySelector(".notice")?.textContent).toBe(friendly));
    expect(root.querySelector(".notice")?.textContent).not.toContain("gaps[0].id");
    expect(root.querySelector(".notice")?.textContent).not.toContain("[NEEDS CLARIFICATION:");
  });

  it("replaces raw contract-shape error messages even when error code is absent", async () => {
    const get = vi.fn(async () => jsonResp({ message: rawContract }, 400));
    const root = newTaskForm(get as unknown as typeof fetch);
    root.querySelector<HTMLTextAreaElement>('textarea[name="text"]')!.value = "add dark mode";
    root.querySelector<HTMLFormElement>("form.new-task-form")!.requestSubmit();

    await vi.waitFor(() => expect(root.querySelector(".notice")?.textContent).toBe(friendly));
  });

  it("replaces planner_invalid contract diagnostics on POST /api/handoffs/{id}/check", async () => {
    const get = vi.fn(async (url: string) => {
      if (url === "/api/handoffs") return jsonResp({ id: "h1", ready: true, repository: "acme/web" });
      return jsonResp({ error: "planner_invalid", message: rawContract }, 400);
    });
    const root = newTaskForm(get as unknown as typeof fetch);
    root.querySelector<HTMLTextAreaElement>('textarea[name="text"]')!.value = "add dark mode";
    root.querySelector<HTMLFormElement>("form.new-task-form")!.requestSubmit();

    await vi.waitFor(() => expect(root.querySelector(".notice")?.textContent).toBe(friendly));
  });

  it("keeps other actionable refusal messages intact", async () => {
    for (const [status, error, message] of [
      [403, "no_write", "You do not have write access to acme/web."],
      [429, "daily_plans_reached", "You have used today's plans. Try again after 00:00 UTC."],
    ] as const) {
      const get = vi.fn(async () => jsonResp({ error, message }, status));
      const root = newTaskForm(get as unknown as typeof fetch);
      root.querySelector<HTMLTextAreaElement>('textarea[name="text"]')!.value = "add dark mode";
      root.querySelector<HTMLFormElement>("form.new-task-form")!.requestSubmit();
      await vi.waitFor(() => expect(root.querySelector(".notice")?.textContent).toBe(message));
    }
  });
});

describe("from the request to its room", () => {
  const broker = () => vi.fn(async (url: string) => url === "/api/handoffs" ? jsonResp({ id: "h1", ready: true, repository: "o/r" })
    : url.endsWith("/check") ? jsonResp({ id: "h1", hash: "x", canStart: true, linked: true, repository: "o/r", title: "fix: the link", body: "b" })
    : jsonResp({ issue: 7, url: "https://github.com/o/r/issues/7", repository: "O/r" }));
  const planned = async (busyWith?: (root: HTMLElement) => void) => {
    const get = broker();
    const root = newTaskForm(get as unknown as typeof fetch, ["o/r"]);
    document.body.append(root);
    const text = root.querySelector("textarea")!;
    text.value = "Fix the link";
    root.querySelector<HTMLElement>('[data-act="plan-task"]')!.focus();
    root.querySelector("form")!.requestSubmit();
    busyWith?.(root);
    const start = await vi.waitFor(() => { const b = root.querySelector<HTMLButtonElement>('[data-act="start-task"]'); expect(b).not.toBeNull(); return b!; });
    await vi.waitFor(() => expect(root.querySelector('[data-act="plan-task"]')!.textContent).toBe("Plan"));
    const type = (v: string) => { text.value = v; text.dispatchEvent(new Event("input")); };
    return { root, get, text, start, type };
  };
  afterEach(() => { document.body.replaceChildren(); sessionStorage.clear(); });

  it("gives an example, and says that nothing runs before the review", () => {
    const root = newTaskForm();
    expect(root.querySelector("textarea")!.placeholder).toMatch(/^Example: /);
    expect(root.querySelector(".new-task-row + .hint")!.textContent).toBe("You review the issue before anything runs.");
  });
  it("puts the focus on the plan when it arrives", async () => {
    const { root } = await planned();
    expect(document.activeElement).toBe(root.querySelector(".new-task-plan-title"));
  });
  it("leaves the focus with a reader who went back to writing", async () => {
    const { text } = await planned((root) => root.querySelector("textarea")!.focus());
    expect(document.activeElement).toBe(text);
  });
  it("marks a plan out of date once the request changes, and never starts it", async () => {
    const { root, get, start, type } = await planned();
    const stale = root.querySelector<HTMLElement>(".new-task-stale")!;
    expect([stale.hidden, start.disabled]).toEqual([true, false]);
    type("Fix another link");
    expect([stale.hidden, start.disabled, start.getAttribute("aria-describedby")]).toEqual([false, true, stale.id]);
    start.disabled = false; // even a press that got through
    start.click();
    expect(get.mock.calls.some(([u]) => String(u).endsWith("/start"))).toBe(false);
    type("Fix the link"); // back to what was planned
    expect([stale.hidden, start.disabled]).toEqual([true, false]);
    const repo = root.querySelector<HTMLSelectElement>('select[name="repository"]')!;
    repo.value = "o/r";
    repo.dispatchEvent(new Event("change"));
    expect(start.disabled).toBe(true);
  });
  it("links the list after Start, then the room once the list has it", async () => {
    const { root, start } = await planned();
    start.click();
    const line = await vi.waitFor(() => { const p = root.querySelector(".new-task-room"); expect(p).not.toBeNull(); return p!; });
    expect(document.activeElement?.textContent).toMatch(/^Filed and started/);
    expect(line.querySelector("a")!.getAttribute("href")).toBe("/?repo=o%2Fr");
    offerTaskRooms(root, [{ id: "zzzzzzzz", repository: "o/other", issue: 7 }, { id: "yyyyyyyy", repository: "o/r", issue: 8 }]);
    expect(line.querySelector("a")!.getAttribute("href")).toBe("/?repo=o%2Fr");
    offerTaskRooms(root, [{ id: "k2p9rt4v", repository: "o/R", issue: 7 }]);
    expect([line.textContent!.trim(), line.querySelector("a")!.getAttribute("href")]).toEqual(["Open the room of #7", "/r/k2p9rt4v"]);
  });
});

describe("recommendations tip line", () => {
  const settle = () => new Promise((r) => setTimeout(r));
  async function plannedWithTip(tip?: object) {
    const calls: { url: string; body: unknown }[] = [];
    const get = vi.fn(async (url: string, init?: RequestInit) => {
      const body = init?.body ? JSON.parse(String(init.body)) : undefined;
      calls.push({ url: String(url), body });
      if (url === "/api/handoffs") return jsonResp({ id: "h1", ready: true, repository: "acme/web" });
      if (url.endsWith("/check")) return jsonResp({ id: "h1", hash: "x", canStart: true, linked: true, repository: "acme/web", title: "fix", body: "b", ...(tip ? { tip } : {}) });
      if (url === "/api/advice/tips") return new Response(null, { status: 204 });
      return jsonResp({ enabled: false, lessons: [] });
    });
    const form = newTaskForm(get as unknown as typeof fetch, ["acme/web"]);
    document.body.replaceChildren(form);
    const text = form.querySelector<HTMLTextAreaElement>("textarea[name=text]")!;
    text.value = "Fix login";
    text.dispatchEvent(new Event("input"));
    form.querySelector("form")!.requestSubmit();
    await vi.waitFor(() => expect(form.querySelector('[data-act="start-task"]')).not.toBeNull());
    return { form, calls };
  }
  async function opened(opts: { draft?: string; repos?: string[]; advice?: object }) {
    if (opts.draft) sessionStorage.setItem(draftKey, JSON.stringify({ text: opts.draft }));
    const calls: { url: string; body: unknown }[] = [];
    const get = vi.fn(async (url: string, init?: RequestInit) => {
      const body = init?.body ? JSON.parse(String(init.body)) : undefined;
      calls.push({ url: String(url), body });
      if (String(url).includes("/api/install")) return jsonResp({ unsafe: [], version: "t", capabilities: { recommendations: true } });
      if (String(url) === "/api/advice") return jsonResp(opts.advice ?? { ask: true, start: true, tips: [] });
      if (String(url) === "/api/advice/tips") return new Response(null, { status: 204 });
      if (String(url) === "/api/handoffs") return jsonResp({ id: "h1", ready: true, repository: "acme/web" });
      if (String(url).endsWith("/check")) return jsonResp({ id: "h1", hash: "x", canStart: true, linked: true, repository: "acme/web", title: "fix", body: "b" });
      return jsonResp({ enabled: false, lessons: [] });
    });
    const form = newTaskForm(get as unknown as typeof fetch, opts.repos ?? ["acme/web"]);
    document.body.replaceChildren(form);
    restoreTaskPlan(form);
    await settle();
    await settle();
    return { form, calls };
  }

  it("the plan shows the tip, and Add completes the request", async () => {
    const { form, calls } = await plannedWithTip({ repository: "acme/web", entry: "scope", pain: "off_course", line: "Next time, say what to leave alone: a path or a feature.", startLine: "Last time this went off course. Say what to leave alone: a path or a feature.", insert: "Leave alone: " });
    expect(form.querySelector(".new-task-tip")!.textContent).toContain("Last time this went off course.");
    form.querySelector<HTMLButtonElement>("[data-act=tip-add]")!.click();
    const text = form.querySelector<HTMLTextAreaElement>("textarea[name=text]")!;
    expect(text.value.endsWith("\nLeave alone: ")).toBe(true);
    expect(document.activeElement).toBe(text);
    expect(calls.at(-1)!.body).toMatchObject({ act: "used", entry: "scope" });
  });

  const scope = { repository: "acme/web", entry: "scope", pain: "off_course", line: "Next time, say what to leave alone.", startLine: "Last time this went off course. Say what to leave alone.", insert: "Leave alone: " };

  it("Add makes the plan stale, and the form says to plan again", async () => {
    const { form } = await plannedWithTip(scope);
    form.querySelector<HTMLButtonElement>("[data-act=tip-add]")!.click();
    expect(form.querySelector<HTMLElement>("#new-task-stale")!.hidden).toBe(false);
    expect(form.querySelector<HTMLButtonElement>("[data-act=start-task]")!.disabled).toBe(true);
  });

  it("another check of the same plan keeps the tip", async () => {
    let checks = 0;
    const get = vi.fn(async (url: string) => {
      if (url === "/api/handoffs") return jsonResp({ id: "h1", ready: true, repository: "acme/web" });
      if (url.endsWith("/check")) return jsonResp({ id: "h1", hash: `x${++checks}`, canStart: true, linked: true, repository: "acme/web", title: "fix", body: "b", ...(checks === 1 ? { tip: scope } : {}) });
      return jsonResp({ enabled: false, lessons: [] });
    });
    const form = newTaskForm(get as unknown as typeof fetch, ["acme/web"]);
    document.body.replaceChildren(form);
    form.querySelector<HTMLTextAreaElement>("textarea[name=text]")!.value = "Fix login";
    form.querySelector("form")!.requestSubmit();
    await vi.waitFor(() => expect(form.querySelector(".new-task-tip")).not.toBeNull());
    form.querySelector<HTMLInputElement>("[name=planFirst]")!.click();
    await vi.waitFor(() => expect(checks).toBe(2));
    await settle();
    expect(form.querySelector(".new-task-tip")).not.toBeNull();
  });

  it("hiding the tip dismisses nothing", async () => {
    const { form, calls } = await plannedWithTip(scope);
    form.querySelector<HTMLButtonElement>("[data-act=tip-hide]")!.click();
    expect(form.querySelector(".new-task-tip")).toBeNull();
    expect(calls.filter((c) => c.url === "/api/advice/tips")).toHaveLength(0);
  });

  const dueTip = { ...scope, state: "open", kept: false, new: true, atStart: true };
  const due = (over: object = {}) => ({ ask: true, start: true, tips: [{ ...dueTip, ...over }] });
  const acts = (calls: { url: string; body: unknown }[]) => calls.filter((c) => c.url === "/api/advice/tips").map((c) => (c.body as { act: string }).act);
  const choose = (form: HTMLElement, name: string) => {
    const repo = form.querySelector<HTMLSelectElement>("select[name=repository]")!;
    repo.value = name;
    repo.dispatchEvent(new Event("change"));
  };

  it("choosing the repository shows its tip before any plan, and counts it once", async () => {
    const { form, calls } = await opened({ advice: due(), repos: ["acme/api", "acme/web"] });
    expect(form.querySelector(".new-task-tip")).toBeNull();
    choose(form, "acme/web");
    expect(form.querySelector(".new-task-tip")!.textContent).toContain(scope.startLine);
    choose(form, "acme/api");
    expect(form.querySelector(".new-task-tip")).toBeNull();
    choose(form, "acme/web");
    expect(form.querySelector(".new-task-tip")).not.toBeNull();
    expect(acts(calls)).toEqual(["shown"]);
  });

  it("Add before Plan completes the request, and that plan can start", async () => {
    const { form, calls } = await opened({ draft: "Fix login", advice: due() });
    choose(form, "acme/web");
    form.querySelector<HTMLButtonElement>("[data-act=tip-add]")!.click();
    expect(form.querySelector<HTMLTextAreaElement>("textarea[name=text]")!.value).toBe("Fix login\nLeave alone: ");
    expect(form.querySelector(".new-task-tip")).toBeNull();
    form.querySelector("form")!.requestSubmit();
    await vi.waitFor(() => expect(form.querySelector<HTMLButtonElement>("[data-act=start-task]")!.disabled).toBe(false));
    expect(acts(calls)).toEqual(["shown", "used"]);
  });

  it("a hidden tip, or one planned without, does not come back", async () => {
    for (const end of ["[data-act=tip-hide]", "[data-act=plan-task]"]) {
      const { form, calls } = await opened({ draft: "Fix login", advice: due(), repos: ["acme/api", "acme/web"] });
      choose(form, "acme/web");
      form.querySelector<HTMLButtonElement>(end)!.click();
      expect(form.querySelector(".new-task-tip")).toBeNull();
      await settle();
      choose(form, "acme/api");
      choose(form, "acme/web");
      expect(form.querySelector(".new-task-tip")).toBeNull();
      expect(acts(calls)).toEqual(["shown"]);
    }
  });

  it("a tip that is not due shows nothing", async () => {
    const { form, calls } = await opened({ advice: due({ atStart: false }) });
    choose(form, "acme/web");
    expect(form.querySelector(".new-task-tip")).toBeNull();
    expect(acts(calls)).toEqual([]);
  });

  it("no tip, no line", async () => {
    const { form } = await plannedWithTip();
    expect(form.querySelector(".new-task-tip")).toBeNull();
  });

  it("a kept tip prefills only the matching selected repository, with no leading newline, and is marked used on submit", async () => {
    const { form, calls } = await opened({
      advice: { ask: true, start: true, tips: [{ repository: "acme/web", entry: "scope", pain: "off_course", line: "…", insert: "Leave alone: ", state: "open", kept: true }] },
      repos: ["acme/api", "acme/web"],
    });
    const repo = form.querySelector<HTMLSelectElement>("select[name=repository]")!;
    const text = form.querySelector<HTMLTextAreaElement>("textarea[name=text]")!;
    expect(repo.value).toBe("");
    expect(text.value).toBe("");
    repo.value = "acme/web";
    repo.dispatchEvent(new Event("change"));
    expect(repo.value).toBe("acme/web");
    expect(text.value).toBe("Leave alone: ");
    expect(calls.filter((c) => c.url === "/api/advice/tips")).toHaveLength(0);
    repo.value = "acme/api";
    repo.dispatchEvent(new Event("change"));
    expect(text.value).toBe("");
    repo.value = "acme/web";
    repo.dispatchEvent(new Event("change"));
    text.value = "Leave alone: billing\nFix login";
    text.dispatchEvent(new Event("input"));
    form.querySelector("form")!.requestSubmit();
    await settle();
    expect(calls.find((c) => c.url === "/api/advice/tips")?.body).toMatchObject({ act: "used", entry: "scope" });
  });

  it("Add into an empty textarea inserts no leading newline", async () => {
    const { form } = await plannedWithTip({ repository: "acme/web", entry: "scope", pain: "off_course", line: "…", insert: "Leave alone: " });
    const text = form.querySelector<HTMLTextAreaElement>("textarea[name=text]")!;
    text.value = "";
    form.querySelector<HTMLButtonElement>("[data-act=tip-add]")!.click();
    expect(text.value).toBe("Leave alone: ");
  });

  it("a draft is never overwritten by a kept tip", async () => {
    const { form } = await opened({
      draft: "Fix the footer",
      advice: { ask: true, start: true, tips: [{ ...dueTip, kept: true }] },
    });
    expect(form.querySelector<HTMLTextAreaElement>("textarea[name=text]")!.value).toBe("Fix the footer");
    choose(form, "acme/web");
    expect(form.querySelector<HTMLTextAreaElement>("textarea[name=text]")!.value).toBe("Fix the footer");
    expect(form.querySelector(".new-task-tip")!.textContent).toContain(scope.startLine);
  });
});

describe("keyboard flow and focus polish", () => {
  afterEach(() => {
    document.body.replaceChildren();
    sessionStorage.clear();
  });

  const checkPayload = (over: Record<string, unknown> = {}) => ({
    id: "h1",
    hash: "sha256:" + "a".repeat(64),
    canStart: true,
    linked: true,
    maintainer: true,
    workflow: "standard",
    repository: "acme/web",
    title: "docs: fix link",
    body: "## Goal\nFix it.",
    defaultChoice: { name: "standard", ceilingUSD: 5.1 },
    activeChoice: { name: "standard", ceilingUSD: 5.1 },
    workflowChoices: [{ name: "standard", ceilingUSD: 5.1 }, { name: "careful", ceilingUSD: 13.6 }],
    plan: { repository: "acme/web", budget: { ceilingUSD: 5.1 }, issues: [{ title: "docs: fix link", body: "## Goal\nFix it." }] },
    ...over,
  });

  it("keeps focus on Workflow and Plan first across renderChecked redraws", async () => {
    let wf = "standard";
    let outcome = "change";
    const get = vi.fn(async (url: string, init?: RequestInit) => {
      const body = init?.body ? (JSON.parse(String(init.body)) as Record<string, string>) : {};
      if (url === "/api/handoffs") return jsonResp({ id: "h1", ready: true, repository: "acme/web" });
      if (url.endsWith("/check")) {
        if (body.workflow) wf = body.workflow;
        if (body.outcome) outcome = body.outcome;
        return jsonResp(checkPayload({
          workflow: wf,
          activeChoice: { name: wf, ceilingUSD: wf === "careful" ? 13.6 : 5.1 },
          plan: { repository: "acme/web", budget: { ceilingUSD: 5.1 }, issues: [{ title: "docs: fix link", body: "## Goal\nFix it.", profile: wf === "careful" ? "careful" : "", outcome }] },
        }));
      }
      return jsonResp({}, 404);
    });
    const root = newTaskForm(get as unknown as typeof fetch, ["acme/web"]);
    document.body.append(root);
    root.querySelector<HTMLTextAreaElement>('textarea[name="text"]')!.value = "Fix link";
    root.querySelector<HTMLFormElement>("form.new-task-form")!.requestSubmit();
    await vi.waitFor(() => expect(root.querySelector('select[name="workflow"]')).not.toBeNull());

    const wfSelect = root.querySelector<HTMLSelectElement>('select[name="workflow"]')!;
    wfSelect.focus();
    wfSelect.value = "careful";
    wfSelect.dispatchEvent(new Event("change"));
    await vi.waitFor(() => expect(wfSelect.isConnected).toBe(false));
    const nextWf = root.querySelector<HTMLSelectElement>('select[name="workflow"]')!;
    expect(document.activeElement).toBe(nextWf);
    expect(nextWf.value).toBe("careful");

    const planFirst = root.querySelector<HTMLInputElement>('input[name="planFirst"]')!;
    planFirst.focus();
    planFirst.checked = true;
    planFirst.dispatchEvent(new Event("change"));
    await vi.waitFor(() => expect(planFirst.isConnected).toBe(false));
    const nextPlanFirst = root.querySelector<HTMLInputElement>('input[name="planFirst"]')!;
    expect(document.activeElement).toBe(nextPlanFirst);
    expect(nextPlanFirst.checked).toBe(true);
  });

  it("submits a clarifying question via its form, sets autocomplete=off, and guards empty submits", async () => {
    const calls: { url: string; body: Record<string, unknown> }[] = [];
    const get = vi.fn(async (url: string, init?: RequestInit) => {
      const body = init?.body ? (JSON.parse(String(init.body)) as Record<string, unknown>) : {};
      calls.push({ url, body });
      if (url === "/api/handoffs") {
        if (!body.answer) {
          return jsonResp({
            id: "hq",
            ready: false,
            question: { text: "Which branch?", recommended: "main" },
            repository: "acme/web",
          });
        }
        return jsonResp({ id: "hq", ready: true });
      }
      if (url === "/api/handoffs/hq/check") return jsonResp(checkPayload({ id: "hq" }));
      return jsonResp({}, 404);
    });
    const root = newTaskForm(get as unknown as typeof fetch, ["acme/web"]);
    document.body.append(root);
    root.querySelector<HTMLTextAreaElement>('textarea[name="text"]')!.value = "Update branch";
    root.querySelector<HTMLFormElement>("form.new-task-form")!.requestSubmit();
    await vi.waitFor(() => expect(root.querySelector("form.new-task-q-actions")).not.toBeNull());

    const qForm = root.querySelector<HTMLFormElement>("form.new-task-q-actions")!;
    const answerInput = qForm.querySelector<HTMLInputElement>('input[name="answer"]')!;
    const answerBtn = qForm.querySelector<HTMLButtonElement>('button[data-act="answer-handoff"]')!;
    const acceptBtn = qForm.querySelector<HTMLButtonElement>('button[data-act="accept-rest"]')!;
    const clearBtn = qForm.querySelector<HTMLButtonElement>('button[data-act="clear-task"]')!;

    expect(answerInput.getAttribute("autocomplete")).toBe("off");
    expect(answerBtn.type).toBe("submit");
    expect(acceptBtn.type).toBe("button");
    expect(clearBtn.type).toBe("button");

    // Empty submit focuses the input and shows an inline notice instead of doing nothing.
    answerBtn.focus();
    answerInput.value = "   ";
    qForm.requestSubmit();
    expect(document.activeElement).toBe(answerInput);
    expect(root.querySelector(".notice")?.textContent).toBe("Enter an answer first.");
    expect(calls).toHaveLength(1);

    // Non-empty submit sends the answer and advances to the plan.
    answerInput.value = "release";
    qForm.requestSubmit();
    await vi.waitFor(() => expect(root.querySelector(".workflow-card")).not.toBeNull());
    expect(calls[1]).toEqual({ url: "/api/handoffs", body: { id: "hq", answer: "release" } });
  });

  it("omits Accept recommendation when the question has no recommendation", async () => {
    const get = vi.fn(async (url: string) => {
      if (url === "/api/handoffs") {
        return jsonResp({
          id: "hq-no-rec",
          ready: false,
          question: { text: "Which environment?" },
          repository: "acme/web",
        });
      }
      return jsonResp({}, 404);
    });
    const root = newTaskForm(get as unknown as typeof fetch, ["acme/web"]);
    document.body.append(root);
    root.querySelector<HTMLTextAreaElement>('textarea[name="text"]')!.value = "Rotate key";
    root.querySelector<HTMLFormElement>("form.new-task-form")!.requestSubmit();
    await vi.waitFor(() => expect(root.querySelector(".new-task-question")).not.toBeNull());

    expect(root.querySelector('button[data-act="accept-rest"]')).toBeNull();
    expect(root.querySelector(".new-task-question .hint")).toBeNull();
  });

  it("keeps the notice live region stably mounted when notices move between controls", async () => {
    const get = vi.fn(async (url: string) => {
      if (url === "/api/handoffs") return jsonResp({ id: "h1", ready: true, repository: "acme/web" });
      if (url.endsWith("/check")) return jsonResp(checkPayload());
      if (url.endsWith("/start")) return jsonResp({ message: "Budget spent." }, 409);
      return jsonResp({}, 404);
    });
    const root = newTaskForm(get as unknown as typeof fetch, ["acme/web"]);
    document.body.append(root);
    const live = root.querySelector<HTMLElement>(':scope > [role="status"].sr-only')!;
    expect(live).not.toBeNull();
    expect(live.getAttribute("aria-live")).toBe("polite");

    // Trigger a form-level notice first.
    root.querySelector<HTMLTextAreaElement>('textarea[name="text"]')!.value = "   ";
    root.querySelector<HTMLFormElement>("form.new-task-form")!.requestSubmit();
    expect(live.textContent).toBe("Describe what should change first.");
    expect(live.parentElement).toBe(root);

    // Trigger a start-level notice beside Start; live region stays in place while announcing.
    const text = root.querySelector<HTMLTextAreaElement>('textarea[name="text"]')!;
    text.value = "Fix link";
    root.querySelector<HTMLFormElement>("form.new-task-form")!.requestSubmit();
    const start = await vi.waitFor(() => {
      const b = root.querySelector<HTMLButtonElement>('button[data-act="start-task"]');
      expect(b).not.toBeNull();
      return b!;
    });
    start.click();
    await vi.waitFor(() => expect(root.querySelector(".notice")?.textContent).toBe("Budget spent."));
    expect(live.textContent).toBe("Budget spent.");
    expect(live.parentElement).toBe(root);
    expect(root.querySelector(".notice")?.getAttribute("role")).toBeNull();
  });

  it("focuses the prompt textarea when submitting whitespace-only text", () => {
    const get = vi.fn();
    const root = newTaskForm(get as unknown as typeof fetch);
    document.body.append(root);
    const text = root.querySelector<HTMLTextAreaElement>('textarea[name="text"]')!;
    const planBtn = root.querySelector<HTMLButtonElement>('[data-act="plan-task"]')!;
    text.value = "   \n  ";
    planBtn.focus();
    root.querySelector<HTMLFormElement>("form.new-task-form")!.requestSubmit();
    expect(root.querySelector(".notice")?.textContent).toBe("Describe what should change first.");
    expect(document.activeElement).toBe(text);
    expect(get).not.toHaveBeenCalled();
  });

  it("uses h2 for The plan and h3 for each draft inside it", async () => {
    const get = vi.fn(async (url: string) =>
      url === "/api/handoffs" ? jsonResp({ id: "h1", ready: true, repository: "acme/web" }) : jsonResp(checkPayload()));
    const root = newTaskForm(get as unknown as typeof fetch, ["acme/web"]);
    document.body.append(root);
    root.querySelector<HTMLTextAreaElement>('textarea[name="text"]')!.value = "Fix link";
    root.querySelector<HTMLFormElement>("form.new-task-form")!.requestSubmit();
    await vi.waitFor(() => expect(root.querySelector(".new-task-plan-title")).not.toBeNull());

    expect(root.querySelector("h2.new-task-plan-title")?.textContent).toBe("The plan");
    expect(root.querySelector("h3.new-task-plan-title")).toBeNull();
    expect(root.querySelector("h3.new-task-title")?.textContent).toBe("docs: fix link");
  });

  it("Start over discards the draft and resets the form from a question or checked plan", async () => {
    let step = 0;
    const get = vi.fn(async (url: string) => {
      if (url === "/api/handoffs") {
        step++;
        if (step === 1) {
          return jsonResp({ id: "hq", ready: false, question: { text: "Which env?" }, repository: "acme/web" });
        }
        return jsonResp({ id: "h2", ready: true, repository: "acme/web" });
      }
      if (url.endsWith("/check")) return jsonResp(checkPayload({ id: "h2" }));
      return jsonResp({}, 404);
    });

    const root = newTaskForm(get as unknown as typeof fetch, ["acme/web"]);
    document.body.append(root);
    const text = root.querySelector<HTMLTextAreaElement>('textarea[name="text"]')!;
    const repo = root.querySelector<HTMLSelectElement>('select[name="repository"]')!;
    const form = root.querySelector<HTMLFormElement>("form.new-task-form")!;

    // 1. From a clarifying question:
    text.value = "First task";
    text.dispatchEvent(new Event("input"));
    repo.value = "acme/web";
    repo.dispatchEvent(new Event("change"));
    setTaskProject(root, { id: "k3f7a2qz", title: "SSO" });
    expect(sessionStorage.getItem(draftKey)).not.toBeNull();

    form.requestSubmit();
    const qClear = await vi.waitFor(() => {
      const b = root.querySelector<HTMLButtonElement>('button[data-act="clear-task"]');
      expect(b).not.toBeNull();
      return b!;
    });
    expect(qClear.classList.contains("btn-quiet")).toBe(true);
    expect(qClear.type).toBe("button");
    qClear.click();

    expect(text.value).toBe("");
    expect(repo.value).toBe("");
    expect((root.querySelector(".new-task-project") as HTMLElement).hidden).toBe(true);
    expect(sessionStorage.getItem(draftKey)).toBeNull();
    expect((root.querySelector(".new-task-preview") as HTMLElement).hidden).toBe(true);
    expect(document.activeElement).toBe(text);

    // 2. From a checked plan preview:
    text.value = "Second task";
    text.dispatchEvent(new Event("input"));
    form.requestSubmit();
    const planClear = await vi.waitFor(() => {
      const b = root.querySelector<HTMLButtonElement>('.new-task-actions button[data-act="clear-task"]');
      expect(b).not.toBeNull();
      return b!;
    });
    expect(planClear.classList.contains("btn-quiet")).toBe(true);
    expect(planClear.type).toBe("button");
    expect(sessionStorage.getItem(draftKey)).not.toBeNull();

    planClear.click();
    expect(text.value).toBe("");
    expect(sessionStorage.getItem(draftKey)).toBeNull();
    expect((root.querySelector(".new-task-preview") as HTMLElement).hidden).toBe(true);
    expect(document.activeElement).toBe(text);
  });
});
