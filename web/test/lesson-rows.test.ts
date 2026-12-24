// SPDX-License-Identifier: Apache-2.0

import { afterEach, describe, expect, it, vi } from "vitest";
import { mountLessonsPage } from "../src/lessons";

const lesson = (number: number, state = "active", over: Record<string, unknown> = {}) => ({
  id: `L-${number}`, number, version: 1, state, text: `Rule ${number}.`, class: "docs", paths: ["docs/**"], taughtBy: "bob", source: "",
  recallCount: 0, lastRecalledAt: null, notRelevantCount: 0, createdAt: "2026-11-01T10:00:00Z", updatedAt: "2026-11-01T10:00:00Z", ...over,
});
const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });

async function page(lessons: ReturnType<typeof lesson>[], act: (url: string, init: RequestInit) => Response | Promise<Response> = () => json({}, 500), search = "?repo=acme/docs") {
  const reads: string[] = [];
  const get = vi.fn(async (url: string, init?: RequestInit) => {
    if (init?.method && init.method !== "GET") return act(url, init);
    if (url === "/api/handoffs/repositories") return json({ repositories: ["acme/docs"] });
    if (!url.startsWith("/api/lessons")) return json({}, 404);
    reads.push(url);
    return json({ enabled: true, repository: "acme/docs", viewer: { canTeach: true, canStop: true, canResume: true, canEdit: true, canCodify: true }, lessons });
  });
  const app = document.createElement("div");
  document.body.append(app);
  await mountLessonsPage(app, get as unknown as typeof fetch, search);
  const row = (n: number) => app.querySelector<HTMLElement>(`#L-${n}`)!;
  const press = (n: number, name: string) => row(n).querySelector<HTMLButtonElement>(`[data-act="${name}"]`)!.click();
  return { app, reads, row, press };
}
afterEach(() => document.body.replaceChildren());

describe("the lessons of a repository", () => {
  it("puts the teach form first, then what is live, then one closed fold per other state", async () => {
    const { app } = await page([lesson(1, "stopped"), lesson(2), lesson(3, "codified"), lesson(4, "proposed"), lesson(5, "suspended"), lesson(6, "stopped")]);
    const form = app.querySelector(".lessons-teach-form")!;
    const list = app.querySelector(".lessons-groups")!;
    expect(form.compareDocumentPosition(list) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect([...list.querySelectorAll(":scope > .lessons-list > .lesson-row")].map((r) => r.id)).toEqual(["L-5", "L-4", "L-2"]);
    const folds = [...list.querySelectorAll<HTMLDetailsElement>("details:not([hidden])")];
    expect(folds.map((d) => [d.querySelector("summary")!.textContent, d.open])).toEqual([["Stopped (2)", false], ["Codified (1)", false]]);
  });

  it("shows the state that was asked for without a fold", async () => {
    const { app, reads } = await page([lesson(1, "stopped")], undefined, "?repo=acme/docs&state=stopped");
    expect(reads[0]).toContain("state=stopped");
    expect(app.querySelector("#L-1")!.closest("details")).toBeNull();
  });

  it("says on one line where it applies, who taught it and what came of it", async () => {
    const { row } = await page([
      lesson(1),
      lesson(2, "active", { class: "", paths: [], recallCount: 3, lastRecalledAt: "2026-11-05T10:00:00Z", notRelevantCount: 1, updatedAt: "2026-11-04T10:00:00Z", source: "https://github.com/acme/docs/pull/7" }),
    ]);
    const facts = (n: number) => row(n).querySelector(".lesson-facts")!.textContent!;
    expect(facts(1)).toMatch(/^docs, docs\/\*\* · Taught by @bob .+ · Never used$/);
    expect(facts(2)).toMatch(/^All tasks · Taught by @bob .+ · Updated .+ · Used 3 times, last .+ · Not relevant for 1 person · from GitHub/);
  });

  it("keeps what is typed in one lesson while another is stopped", async () => {
    const { app, reads, row, press } = await page([lesson(1), lesson(2)], () => json({ lesson: lesson(2, "stopped") }));
    press(1, "edit-lesson");
    const text = row(1).querySelector("textarea")!;
    text.value = "Half a rule";
    press(1, "edit-lesson");
    expect(row(1).querySelector("textarea")).toBe(text);
    press(2, "stop-lesson");
    app.querySelector<HTMLButtonElement>('[data-act="confirm-box-confirm"]')!.click();
    await vi.waitFor(() => expect(row(2).closest("details")).not.toBeNull());
    expect(text.isConnected && text.value).toBe("Half a rule");
    expect(document.activeElement).toBe(row(2).closest("details")!.querySelector("summary"));
    expect(reads).toHaveLength(1);
  });

  it("says in the row why an act was refused, and keeps the lesson where it is", async () => {
    const { row, press } = await page([lesson(1, "suspended")], () => json({ code: "bad_transition", message: "Not now." }, 409));
    press(1, "resume-lesson");
    await vi.waitFor(() => expect(row(1).querySelector('[role="alert"]')!.textContent).toBe("Not now."));
    expect(row(1).dataset.state).toBe("suspended");
    expect(row(1).querySelector<HTMLButtonElement>('[data-act="resume-lesson"]')!.disabled).toBe(false);
  });

  it("leaves the keyboard in the row it resumed", async () => {
    const { row, press } = await page([lesson(1, "suspended")], () => json({ lesson: lesson(1) }));
    press(1, "resume-lesson");
    await vi.waitFor(() => expect(row(1).dataset.state).toBe("active"));
    expect(row(1).contains(document.activeElement)).toBe(true);
  });

  it("names every control of a row by its lesson", async () => {
    const { row, press } = await page([lesson(1)]);
    press(1, "edit-lesson");
    const names = [...row(1).querySelectorAll("button, input, textarea")].map((c) => c.getAttribute("aria-label"));
    expect(names).toEqual(["Edit L-1", "Stop L-1", "Codify L-1", "Rule of L-1", "Task class of L-1", "Paths of L-1", "Save L-1", "Cancel the edit of L-1"]);
  });

  it("closes the form on Cancel and gives the keyboard back to Edit", async () => {
    const { row, press } = await page([lesson(1)]);
    press(1, "edit-lesson");
    press(1, "cancel-edit-lesson");
    expect(row(1).querySelector("form")).toBeNull();
    expect(document.activeElement).toBe(row(1).querySelector('[data-act="edit-lesson"]'));
  });

  it("shows the other person's version, keeps the text, and saves over theirs on the next Save", async () => {
    const lessons = [lesson(1)];
    const sent: number[] = [];
    const { row, press } = await page(lessons, (_u, init) => {
      const body = JSON.parse(String(init.body)) as { version: number; text: string };
      sent.push(body.version);
      if (body.version === 1) { lessons[0] = lesson(1, "active", { version: 2, text: "Theirs." }); return json({ code: "version_conflict", message: "changed" }, 409); }
      return json({ lesson: lesson(1, "active", { version: 3, text: body.text }) });
    });
    press(1, "edit-lesson");
    const form = row(1).querySelector("form")!;
    form.querySelector("textarea")!.value = "Mine.";
    form.dispatchEvent(new Event("submit", { cancelable: true }));
    await vi.waitFor(() => expect(row(1).querySelector(".lesson-text")!.textContent).toBe("Theirs."));
    expect(form.querySelector("textarea")!.value).toBe("Mine.");
    await vi.waitFor(() => expect(form.querySelector<HTMLButtonElement>('[type="submit"]')!.disabled).toBe(false));
    form.dispatchEvent(new Event("submit", { cancelable: true }));
    await vi.waitFor(() => expect(row(1).querySelector(".lesson-text")!.textContent).toBe("Mine."));
    expect(sent).toEqual([1, 2]);
    expect(row(1).querySelector("form")).toBeNull();
  });
});
