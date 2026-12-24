// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it, vi } from "vitest";
import { mountRoomLessons } from "../src/room-lessons";

function jsonResp(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function makeLesson(n: number, state = "active") {
  return {
    id: `L-${n}`,
    number: n,
    version: 1,
    state,
    text: `Lesson ${n} rule.`,
    class: "docs",
    paths: [],
    taughtBy: "bob",
    source: `https://github.com/Smana/maku/issues/${n}`,
    recallCount: 1,
    lastRecalledAt: "2026-12-01T10:00:00Z",
    notRelevantCount: 0,
    createdAt: "2026-12-01T09:00:00Z",
    updatedAt: "2026-12-01T09:00:00Z",
  };
}

describe("mountRoomLessons", () => {
  it("lists all 3 recalled lessons, posts Not relevant here with roomID and runID, and refetches", async () => {
    const posts: { url: string; body: unknown }[] = [];
    let votes = 0;

    const get = vi.fn(async (url: string, init?: RequestInit) => {
      if (init?.method === "POST") {
        votes++;
        posts.push({ url, body: JSON.parse(String(init.body)) });
        return jsonResp({ lesson: { ...makeLesson(1), notRelevantCount: votes } });
      }
      if (url === "/api/rooms/3kq7x2ma/lessons") {
        return jsonResp({
          enabled: true,
          repository: "smana/maku",
          viewer: { canTeach: false, canStop: false, canResume: false },
          runs: [
            {
              runID: "r1aaaaaa",
              role: "implementer",
              outcome: "served",
              at: "2026-12-01T10:00:00Z",
              lessons: [
                { ...makeLesson(1), notRelevantCount: votes },
                makeLesson(2),
                makeLesson(3),
              ],
            },
          ],
        });
      }
      return jsonResp({}, 404);
    });

    const host = document.createElement("div");
    const ctrl = mountRoomLessons(host, "3kq7x2ma", get as unknown as typeof fetch);
    await ctrl.refresh();

    expect(host.textContent).toContain("3 lessons");
    expect(host.textContent).toContain("Lesson 1 rule.");
    expect(host.textContent).toContain("Lesson 2 rule.");
    expect(host.textContent).toContain("Lesson 3 rule.");
    // Reader sees Not relevant here, never Stop.
    expect(host.querySelectorAll('button[data-act="not-relevant"]')).toHaveLength(3);
    expect(host.querySelector('button[data-act="stop-lesson"]')).toBeNull();

    const firstVote = host.querySelector<HTMLButtonElement>('button[data-act="not-relevant"]')!;
    firstVote.click();

    await vi.waitFor(() => expect(votes).toBe(1));
    expect(posts).toEqual([
      {
        url: "/api/lessons/smana/maku/1/actions",
        body: { action: "not_relevant", roomID: "3kq7x2ma", runID: "r1aaaaaa" },
      },
    ]);
    await vi.waitFor(() => expect(get).toHaveBeenCalledTimes(3));
  });

  it("shows Stop only for writers and refetches after stopping", async () => {
    let state = "active";
    const posts: { url: string; body: unknown }[] = [];

    const get = vi.fn(async (url: string, init?: RequestInit) => {
      if (init?.method === "POST") {
        posts.push({ url, body: JSON.parse(String(init.body)) });
        state = "stopped";
        return jsonResp({ lesson: makeLesson(1, "stopped") });
      }
      return jsonResp({
        enabled: true,
        repository: "smana/maku",
        viewer: { canTeach: true, canStop: true, canResume: true },
        runs: [
          {
            runID: "r1aaaaaa",
            role: "implementer",
            outcome: "served",
            at: "2026-12-01T10:00:00Z",
            lessons: [makeLesson(1, state)],
          },
        ],
      });
    });

    const host = document.createElement("div");
    const ctrl = mountRoomLessons(host, "3kq7x2ma", get as unknown as typeof fetch);
    await ctrl.refresh();

    const stopBtn = host.querySelector<HTMLButtonElement>('button[data-act="stop-lesson"]')!;
    expect(stopBtn).not.toBeNull();
    stopBtn.click();
    expect(posts).toHaveLength(0); // it asks first
    host.querySelector<HTMLButtonElement>('[data-act="confirm-box-confirm"]')!.click();

    await vi.waitFor(() => expect(posts).toHaveLength(1));
    expect(posts[0]).toEqual({
      url: "/api/lessons/smana/maku/1/actions",
      body: { action: "stop" },
    });
    await vi.waitFor(() => expect(host.querySelector('button[data-act="stop-lesson"]')).toBeNull());
  });

  it("renders skipped and unavailable run messages", async () => {
    const get = vi.fn(async () =>
      jsonResp({
        enabled: true,
        repository: "smana/maku",
        viewer: { canTeach: false, canStop: false, canResume: false },
        runs: [
          { runID: "r1aaaaaa", role: "implementer", outcome: "skipped", lessons: [], at: "2026-12-01T10:00:00Z" },
          { runID: "r2aaaaaa", role: "reviewer", outcome: "unavailable", lessons: [], at: "2026-12-01T10:05:00Z" },
        ],
      }),
    );

    const host = document.createElement("div");
    const ctrl = mountRoomLessons(host, "3kq7x2ma", get as unknown as typeof fetch);
    await ctrl.refresh();

    expect(host.textContent).toContain("Lessons skipped for this task");
    expect(host.textContent).toContain("Lessons unavailable when this run started");
  });

  it("renders nothing at all when no run recalled a lesson, and leaves out a run that recalled none", async () => {
    const run = (runID: string, role: string, lessons: unknown[] = []) => ({ runID, role, outcome: "recalled", lessons, at: "2026-12-01T10:00:00Z" });
    const lesson = { id: "L-1", number: 1, version: 1, state: "active", text: "Run task check.", class: "", paths: [], taughtBy: "human:a",
      source: "", recallCount: 1, lastRecalledAt: null, notRelevantCount: 0 };
    const read = (runs: unknown[]) => vi.fn(async () => jsonResp({ enabled: true, repository: "smana/maku", viewer: { canTeach: false, canStop: false }, runs }));
    const none = document.createElement("div");
    await mountRoomLessons(none, "3kq7x2ma", read([run("r1aaaaaa", "implementer"), run("r2aaaaaa", "reviewer")]) as unknown as typeof fetch).refresh();
    expect(none.childElementCount).toBe(0);
    const some = document.createElement("div");
    await mountRoomLessons(some, "3kq7x2ma", read([run("r1aaaaaa", "implementer", [lesson]), run("r2aaaaaa", "reviewer")]) as unknown as typeof fetch).refresh();
    expect(some.querySelectorAll(".room-lessons-run")).toHaveLength(1);
    expect(some.textContent).not.toContain("No lessons recalled");
    expect(some.textContent).toContain("implementer · 1 lesson");
  });

  it("renders nothing when learning is disabled", async () => {
    const get = vi.fn(async () => jsonResp({ enabled: false }));
    const host = document.createElement("div");
    const ctrl = mountRoomLessons(host, "3kq7x2ma", get as unknown as typeof fetch);
    await ctrl.refresh();

    expect(host.childElementCount).toBe(0);
    expect(host.textContent).toBe("");
  });

  it("shows suspended state and message after the third vote refreshes the list", async () => {
    let state = "active";
    let notRelevantCount = 2;

    const get = vi.fn(async (_url: string, init?: RequestInit) => {
      if (init?.method === "POST") {
        state = "suspended";
        notRelevantCount = 3;
        return jsonResp({ lesson: { ...makeLesson(1, state), notRelevantCount } });
      }
      return jsonResp({
        enabled: true,
        repository: "smana/maku",
        viewer: { canTeach: false, canStop: false, canResume: false },
        runs: [
          {
            runID: "r1aaaaaa",
            role: "implementer",
            outcome: "served",
            at: "2026-12-01T10:00:00Z",
            lessons: [{ ...makeLesson(1, state), notRelevantCount }],
          },
        ],
      });
    });

    const host = document.createElement("div");
    const ctrl = mountRoomLessons(host, "3kq7x2ma", get as unknown as typeof fetch);
    await ctrl.refresh();

    host.querySelector<HTMLButtonElement>('button[data-act="not-relevant"]')!.click();

    await vi.waitFor(() => expect(host.querySelector(".state-pill")?.textContent).toBe("Suspended"));
    expect(host.textContent).toContain("Suspended: 3 people marked it not relevant");
    expect(host.querySelector('button[data-act="not-relevant"]')).toBeNull();
  });

  it("deep-links Manage lessons and the omitted-count badge to /learning?repo=...", async () => {
    const get = vi.fn(async () =>
      jsonResp({
        enabled: true,
        repository: "Smana/maku",
        viewer: { canTeach: false, canStop: false, canResume: false },
        runs: [
          {
            runID: "r1aaaaaa",
            role: "implementer",
            outcome: "served",
            at: "2026-12-01T10:00:00Z",
            omitted: 2,
            lessons: [makeLesson(1)],
          },
        ],
      }),
    );

    const host = document.createElement("div");
    const ctrl = mountRoomLessons(host, "3kq7x2ma", get as unknown as typeof fetch);
    await ctrl.refresh();

    const manage = host.querySelector<HTMLAnchorElement>("a.room-lessons-manage")!;
    expect(manage).not.toBeNull();
    expect(manage.textContent).toBe("Manage lessons");
    expect(manage.getAttribute("href")).toBe("/learning?repo=Smana%2Fmaku");

    const omitted = host.querySelector<HTMLAnchorElement>("a.room-lessons-omitted")!;
    expect(omitted).not.toBeNull();
    expect(omitted.textContent).toBe("2 more did not fit");
    expect(omitted.getAttribute("href")).toBe("/learning?repo=Smana%2Fmaku");
  });

  it("leaves its folds, focus and open box alone when a summary changes nothing here", async () => {
    let recalls = 1;
    const get = vi.fn(async () => jsonResp({ enabled: true, repository: "smana/maku", viewer: { canTeach: false, canStop: true, canResume: false },
      runs: ["r1aaaaaa", "r2aaaaaa"].map((runID) => ({ runID, role: "implementer", outcome: "served", at: "2026-12-01T10:00:00Z", lessons: [{ ...makeLesson(1), recallCount: recalls }] })) }));
    const host = document.createElement("div");
    document.body.replaceChildren(host);
    const ctrl = mountRoomLessons(host, "3kq7x2ma", get as unknown as typeof fetch);
    await ctrl.refresh();
    const folds = () => [...host.querySelectorAll<HTMLDetailsElement>("details")];
    const first = folds()[0];
    first.open = false;
    await ctrl.refresh();
    expect(folds()[0]).toBe(first); // unchanged: not rebuilt
    folds()[1].querySelector("summary")!.focus();
    recalls = 2;
    await ctrl.refresh();
    expect(folds()[0]).not.toBe(first);
    expect(folds().map((d) => d.open)).toEqual([false, true]);
    expect(document.activeElement).toBe(folds()[1].querySelector("summary"));
    host.querySelector<HTMLButtonElement>('[data-act="stop-lesson"]')!.click();
    recalls = 3;
    await ctrl.refresh();
    expect(host.querySelector(".confirm-box")).not.toBeNull();
  });
});
