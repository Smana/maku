// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it, vi } from "vitest";
import { mountLessonsPage } from "../src/lessons";

function jsonResp(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

describe("mountLessonsPage", () => {
  it("shows Lessons are off and learning.enabled: true, without a Skills link when skills are off", async () => {
    const get = vi.fn(async (url: string) =>
      url === "/api/install" ? jsonResp({ unsafe: [], capabilities: { skills: false } }) : jsonResp({ enabled: false }));
    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku");
    await vi.waitFor(() => expect(get).toHaveBeenCalledWith("/api/install", expect.anything()));
    await new Promise((r) => setTimeout(r, 0));

    expect(app.querySelector(".lessons-off h2")?.textContent).toBe("Lessons are off");
    expect(app.querySelector(".lessons-off a")).toBeNull();
    expect(app.textContent).not.toContain("Run skills don't need them");
    expect(app.textContent).toContain("learning.enabled: true");
    expect(app.querySelector('form[data-act="teach-lesson"]')).toBeNull();
  });

  it("links the Skills tab from the Lessons-off card when skills are on", async () => {
    const get = vi.fn(async (url: string) =>
      url === "/api/install" ? jsonResp({ unsafe: [], capabilities: { skills: true } }) : jsonResp({ enabled: false }));
    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=lessons");
    await vi.waitFor(() => expect(app.querySelector(".lessons-off a")?.getAttribute("href")).toBe("/learning?repo=Smana%2Fmaku&tab=skills"));
    expect(app.textContent).toContain("learning.enabled: true");
  });

  it("keeps a disabled placeholder option and selects it when the repository is not listed", async () => {
    const get = vi.fn(async (url: string) => {
      if (url === "/api/handoffs/repositories") return jsonResp({ repositories: ["Smana/maku"] });
      if (url.includes("repo=Smana%2Fother")) return jsonResp({ code: "not_permitted", message: "no" }, 403);
      return jsonResp({ enabled: true, repository: "smana/maku", viewer: { canTeach: false, canStop: false, canResume: false }, lessons: [] });
    });
    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/other");
    await vi.waitFor(() => expect(app.querySelector(".lessons-error")).not.toBeNull());
    const select = app.querySelector<HTMLSelectElement>('select[name="repository"]')!;
    const none = [...select.options].find((o) => o.value === "");
    expect(none?.disabled).toBe(true);
    expect(none?.textContent).toBe("Select a repository…");
    expect(select.value).toBe("");
  });

  it("Retry after a failed skills load that succeeds selects the repository", async () => {
    let skillsCalls = 0;
    const get = vi.fn(async (url: string) => {
      if (url === "/api/handoffs/repositories") return jsonResp({ repositories: ["Smana/maku"] });
      if (url.startsWith("/api/skills")) {
        skillsCalls++;
        return skillsCalls === 1 ? jsonResp({ code: "boom", message: "down" }, 500) : jsonResp({ enabled: true, repository: "smana/maku", viewer: {}, skills: [] });
      }
      return jsonResp({}, 404);
    });
    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/other&tab=skills");
    await vi.waitFor(() => expect(app.querySelector('.lessons-error button[data-act="retry"]')).not.toBeNull());
    const select = app.querySelector<HTMLSelectElement>('select[name="repository"]')!;
    expect(select.value).toBe("");
    app.querySelector<HTMLButtonElement>('.lessons-error button[data-act="retry"]')!.click();
    await vi.waitFor(() => expect(skillsCalls).toBe(2));
    await vi.waitFor(() => expect(app.querySelector(".lessons-error")).toBeNull());
    await vi.waitFor(() => expect(select.value).toBe("Smana/other"));
  });

  it("shows No lessons yet, three copyable examples, and Teach a lesson form when enabled with zero lessons", async () => {
    const get = vi.fn(async (url: string) => {
      if (url.startsWith("/api/lessons")) {
        return jsonResp({
          enabled: true,
          repository: "smana/maku",
          viewer: { canTeach: true, canStop: true, canResume: true },
          lessons: [],
          omittedLastRun: 0,
        });
      }
      if (url === "/api/handoffs/repositories") {
        return jsonResp({ repositories: ["Smana/maku"] });
      }
      return jsonResp({}, 404);
    });

    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku");

    expect(app.textContent).toContain("No lessons yet");
    expect(app.querySelectorAll(".lesson-example")).toHaveLength(3);
    expect(app.querySelectorAll('button[data-act="copy-example"]')).toHaveLength(3);
    expect(app.querySelector('form[data-act="teach-lesson"]')).not.toBeNull();
    expect(app.querySelector('form[data-act="teach-lesson"] button[type="submit"]')?.textContent).toContain("Teach a lesson");
  });

  it("hides Teach, Stop, and Resume controls from a reader", async () => {
    const get = vi.fn(async (url: string) => {
      if (url.startsWith("/api/lessons")) {
        return jsonResp({
          enabled: true,
          repository: "smana/maku",
          viewer: { canTeach: false, canStop: false, canResume: false },
          lessons: [
            {
              id: "L-1",
              number: 1,
              version: 1,
              state: "active",
              text: "Run task check.",
              class: "docs",
              paths: ["docs/**"],
              taughtBy: "bob",
              source: "",
              recallCount: 2,
              lastRecalledAt: "2026-12-01T10:00:00Z",
              notRelevantCount: 0,
              createdAt: "2026-11-30T10:00:00Z",
              updatedAt: "2026-12-01T10:00:00Z",
            },
            {
              id: "L-2",
              number: 2,
              version: 1,
              state: "stopped",
              text: "Old rule.",
              class: "",
              paths: [],
              taughtBy: "bob",
              source: "",
              recallCount: 0,
              lastRecalledAt: null,
              notRelevantCount: 0,
              createdAt: "2026-11-29T10:00:00Z",
              updatedAt: "2026-11-29T10:00:00Z",
            },
          ],
          omittedLastRun: 0,
        });
      }
      return jsonResp({ repositories: ["Smana/maku"] });
    });

    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku");

    expect(app.textContent).toContain("Run task check.");
    expect(app.querySelector('form[data-act="teach-lesson"]')).toBeNull();
    expect(app.querySelector('button[data-act="stop-lesson"]')).toBeNull();
    expect(app.querySelector('button[data-act="resume-lesson"]')).toBeNull();
    expect(app.querySelector('button[data-act="edit-lesson"]')).toBeNull();
    expect(app.querySelector('button[data-act="codify-lesson"]')).toBeNull();
    expect(app.querySelector(".lesson-votes")).toBeNull();
  });

  it("shows server refusal message verbatim and renders untrusted text as text only", async () => {
    const xss = "<img src=x onerror=alert(1)>";
    const refusalMsg = "You need write access to smana/maku to teach a lesson.";
    let postCount = 0;

    const get = vi.fn(async (url: string, init?: RequestInit) => {
      if (init?.method === "POST" && url === "/api/lessons") {
        postCount++;
        return jsonResp({ code: "not_permitted", message: refusalMsg }, 403);
      }
      if (url.startsWith("/api/lessons")) {
        return jsonResp({
          enabled: true,
          repository: "smana/maku",
          viewer: { canTeach: true, canStop: true, canResume: true },
          lessons: [
            {
              id: "L-1",
              number: 1,
              version: 1,
              state: "active",
              text: xss,
              class: "",
              paths: [],
              taughtBy: "bob",
              source: "",
              recallCount: 3,
              lastRecalledAt: "2026-12-01T12:00:00Z",
              notRelevantCount: 1,
              createdAt: "2026-12-01T08:00:00Z",
              updatedAt: "2026-12-01T09:00:00Z",
            },
          ],
          omittedLastRun: 0,
        });
      }
      return jsonResp({ repositories: ["Smana/maku"] });
    });

    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku");

    // XSS payload must render as text, never an element.
    expect(app.querySelector(".lessons-list img")).toBeNull();
    expect(app.textContent).toContain(xss);

    // Every lesson shows taught and last-used times (via <time> elements with datetime).
    const times = [...app.querySelectorAll(".lesson-card time")].map((t) => t.getAttribute("datetime"));
    expect(times).toContain("2026-12-01T08:00:00Z");
    expect(times).toContain("2026-12-01T12:00:00Z");

    // Submit teach form -> server refusal shown verbatim.
    const input = app.querySelector<HTMLTextAreaElement>('form[data-act="teach-lesson"] textarea[name="text"]')!;
    input.value = "Always run checks.";
    app.querySelector<HTMLFormElement>('form[data-act="teach-lesson"]')!.dispatchEvent(new Event("submit", { cancelable: true }));

    await vi.waitFor(() => expect(app.querySelector('[role="alert"], .lessons-notice')?.textContent).toContain(refusalMsg));
    expect(postCount).toBe(1);
  });

  it("clears the previous repository list and disables actions when switching repository fails", async () => {
    const get = vi.fn(async (url: string) => {
      if (url === "/api/handoffs/repositories") {
        return jsonResp({ repositories: ["Smana/maku", "Smana/other"] });
      }
      if (url.includes("repo=Smana%2Fmaku") || url.includes("repo=smana%2Fmaku")) {
        return jsonResp({
          enabled: true,
          repository: "smana/maku",
          viewer: { canTeach: true, canStop: true, canResume: true },
          lessons: [
            {
              id: "L-1",
              number: 1,
              version: 1,
              state: "active",
              text: "Lesson from maku.",
              class: "",
              paths: [],
              taughtBy: "bob",
              source: "",
              recallCount: 0,
              lastRecalledAt: null,
              notRelevantCount: 0,
              createdAt: "2026-12-01T08:00:00Z",
              updatedAt: "2026-12-01T08:00:00Z",
            },
          ],
          omittedLastRun: 0,
        });
      }
      if (url.includes("repo=Smana%2Fother")) {
        return jsonResp({ code: "not_permitted", message: "You need read access to Smana/other to view its lessons." }, 403);
      }
      return jsonResp({}, 404);
    });

    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku");
    expect(app.textContent).toContain("Lesson from maku.");

    const select = app.querySelector<HTMLSelectElement>('select[name="repository"]')!;
    select.value = "Smana/other";
    select.dispatchEvent(new Event("change"));

    await vi.waitFor(() =>
      expect(app.querySelector(".lessons-error h2")?.textContent).toBe("Couldn't load lessons for Smana/other"),
    );
    expect(app.querySelector(".lessons-error")?.textContent).toContain("You need read access to Smana/other to view its lessons.");
    expect(app.querySelector('.lessons-error button[data-act="retry"]')).not.toBeNull();
    expect(app.textContent).not.toContain("Lesson from maku.");
    expect(app.querySelectorAll(".lesson-card")).toHaveLength(0);
    expect(app.querySelector('form[data-act="teach-lesson"]')).toBeNull();
  });

  it("disables action buttons while in flight and refetches after stopping", async () => {
    let state = "active";
    let resolveStop!: (r: Response) => void;
    const stopPromise = new Promise<Response>((res) => {
      resolveStop = res;
    });
    let listCalls = 0;

    const get = vi.fn(async (url: string, init?: RequestInit) => {
      if (init?.method === "POST" && url === "/api/lessons/smana/maku/1/actions") {
        state = "stopped";
        return stopPromise;
      }
      if (url.startsWith("/api/lessons")) {
        listCalls++;
        return jsonResp({
          enabled: true,
          repository: "smana/maku",
          viewer: { canTeach: true, canStop: true, canResume: true },
          lessons: [
            {
              id: "L-1",
              number: 1,
              version: 1,
              state,
              text: "Run checks.",
              class: "",
              paths: [],
              taughtBy: "bob",
              source: "",
              recallCount: 0,
              lastRecalledAt: null,
              notRelevantCount: 0,
              createdAt: "2026-12-01T08:00:00Z",
              updatedAt: "2026-12-01T08:00:00Z",
            },
          ],
          omittedLastRun: 0,
        });
      }
      return jsonResp({ repositories: ["Smana/maku"] });
    });

    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku");
    expect(listCalls).toBe(1);

    const stopBtn = app.querySelector<HTMLButtonElement>('button[data-act="stop-lesson"]')!;
    stopBtn.click();
    expect(stopBtn.disabled).toBe(true);

    resolveStop(jsonResp({
      lesson: {
        id: "L-1",
        number: 1,
        version: 1,
        state: "stopped",
        text: "Run checks.",
        class: "",
        paths: [],
        taughtBy: "bob",
        source: "",
        recallCount: 0,
        lastRecalledAt: null,
        notRelevantCount: 0,
        createdAt: "2026-12-01T08:00:00Z",
        updatedAt: "2026-12-01T09:00:00Z",
      },
    }));

    await vi.waitFor(() => expect(listCalls).toBe(2));
    expect(app.querySelector('button[data-act="resume-lesson"]')).not.toBeNull();
  });

  it("keeps the Lesson saved notice visible after reloading the list", async () => {
    const lessons: Record<string, unknown>[] = [];
    const get = vi.fn(async (url: string, init?: RequestInit) => {
      if (init?.method === "POST" && url === "/api/lessons") {
        const body = JSON.parse(String(init.body)) as { text: string; class?: string };
        const created = {
          id: "L-1",
          number: 1,
          version: 1,
          state: "active",
          text: body.text,
          class: body.class ?? "",
          paths: [],
          taughtBy: "bob",
          source: "",
          recallCount: 0,
          lastRecalledAt: null,
          notRelevantCount: 0,
          createdAt: "2026-12-01T10:00:00Z",
          updatedAt: "2026-12-01T10:00:00Z",
        };
        lessons.push(created);
        return jsonResp({ lesson: created }, 201);
      }
      if (url.startsWith("/api/lessons")) {
        return jsonResp({
          enabled: true,
          repository: "smana/maku",
          viewer: { canTeach: true, canStop: true, canResume: true },
          lessons,
          omittedLastRun: 0,
        });
      }
      return jsonResp({ repositories: ["Smana/maku"] });
    });

    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku");

    const textInput = app.querySelector<HTMLTextAreaElement>('form[data-act="teach-lesson"] textarea[name="text"]')!;
    textInput.value = "Always run checks.";
    app.querySelector<HTMLFormElement>('form[data-act="teach-lesson"]')!.dispatchEvent(new Event("submit", { cancelable: true }));

    await vi.waitFor(() => expect(app.textContent).toContain("Always run checks."));
    expect(app.querySelector(".lessons-notice")?.textContent).toBe("Lesson saved.");
  });

  it("lets writers edit inline sending the loaded version and surfaces 409 conflicts", async () => {
    let current = {
      id: "L-1",
      number: 1,
      version: 3,
      state: "active",
      text: "Old rule.",
      class: "docs",
      paths: ["docs/**"],
      taughtBy: "bob",
      source: "",
      recallCount: 1,
      lastRecalledAt: null,
      notRelevantCount: 0,
      readyToCodify: false,
      createdAt: "2026-12-01T08:00:00Z",
      updatedAt: "2026-12-01T08:00:00Z",
    };
    const patches: unknown[] = [];
    let failConflict = false;

    const get = vi.fn(async (url: string, init?: RequestInit) => {
      if (init?.method === "PATCH" && url === "/api/lessons/smana/maku/1") {
        const body = JSON.parse(String(init.body)) as { version: number; text?: string; class?: string; paths?: string[] };
        patches.push(body);
        if (failConflict) {
          return jsonResp({ code: "version_conflict", message: "L-1 changed since you opened it; reload." }, 409);
        }
        current = {
          ...current,
          version: current.version + 1,
          text: body.text ?? current.text,
          class: body.class ?? current.class,
          paths: body.paths ?? current.paths,
        };
        return jsonResp({ lesson: current });
      }
      if (url.startsWith("/api/lessons")) {
        return jsonResp({
          enabled: true,
          repository: "smana/maku",
          viewer: { canTeach: true, canStop: true, canResume: true, canEdit: true, canCodify: true },
          lessons: [current],
          omittedLastRun: 0,
        });
      }
      return jsonResp({ repositories: ["Smana/maku"] });
    });

    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku");

    app.querySelector<HTMLButtonElement>('button[data-act="edit-lesson"]')!.click();
    const form = app.querySelector<HTMLFormElement>('form[data-act="edit-lesson-form"]')!;
    expect(form).not.toBeNull();
    form.querySelector<HTMLTextAreaElement>('textarea[name="text"]')!.value = "New rule.";
    form.querySelector<HTMLInputElement>('input[name="class"]')!.value = "helm";
    form.querySelector<HTMLInputElement>('input[name="paths"]')!.value = "charts/**, docs/**";
    form.dispatchEvent(new Event("submit", { cancelable: true }));

    await vi.waitFor(() => expect(app.textContent).toContain("New rule."));
    expect(patches[0]).toEqual({ version: 3, text: "New rule.", class: "helm", paths: ["charts/**", "docs/**"] });
    expect(app.querySelector(".lessons-notice")?.textContent).toBe("Lesson updated.");

    failConflict = true;
    app.querySelector<HTMLButtonElement>('button[data-act="edit-lesson"]')!.click();
    const form2 = app.querySelector<HTMLFormElement>('form[data-act="edit-lesson-form"]')!;
    form2.querySelector<HTMLTextAreaElement>('textarea[name="text"]')!.value = "Stale edit.";
    form2.dispatchEvent(new Event("submit", { cancelable: true }));

    await vi.waitFor(() =>
      expect(app.querySelector(".lessons-notice")?.textContent).toBe("L-1 changed since you opened it; reload."),
    );
  });

  it("lists suspended lessons first with vote details, cap report, ready-to-codify badge, and Codify PR link", async () => {
    let codifyPR: number | null = null;
    const get = vi.fn(async (url: string, init?: RequestInit) => {
      if (init?.method === "POST" && url === "/api/lessons/smana/maku/1/actions") {
        codifyPR = 42;
        return jsonResp({
          lesson: {
            id: "L-1",
            number: 1,
            version: 1,
            state: "active",
            text: "Proven rule.",
            class: "docs",
            paths: [],
            taughtBy: "bob",
            source: "",
            recallCount: 12,
            lastRecalledAt: "2026-12-01T10:00:00Z",
            notRelevantCount: 0,
            readyToCodify: true,
            codifyPR,
            createdAt: "2026-11-01T10:00:00Z",
            updatedAt: "2026-12-01T10:00:00Z",
          },
          pullRequest: { number: 42, url: "https://github.com/Smana/maku/pull/42", created: true },
        });
      }
      if (url.startsWith("/api/lessons")) {
        return jsonResp({
          enabled: true,
          repository: "smana/maku",
          viewer: { canTeach: true, canStop: true, canResume: true, canEdit: true, canCodify: true },
          omittedLastRun: 3,
          lessons: [
            {
              id: "L-1",
              number: 1,
              version: 1,
              state: "active",
              text: "Proven rule.",
              class: "docs",
              paths: [],
              taughtBy: "bob",
              source: "",
              recallCount: 12,
              lastRecalledAt: "2026-12-01T10:00:00Z",
              notRelevantCount: 0,
              readyToCodify: true,
              codifyPR,
              createdAt: "2026-11-01T10:00:00Z",
              updatedAt: "2026-12-01T10:00:00Z",
            },
            {
              id: "L-2",
              number: 2,
              version: 1,
              state: "suspended",
              text: "Noisy rule.",
              class: "docs",
              paths: [],
              taughtBy: "bob",
              source: "",
              recallCount: 3,
              lastRecalledAt: "2026-12-01T09:00:00Z",
              notRelevantCount: 3,
              attention: "suspended_by_votes",
              votes: [
                { actor: "alice", roomID: "r1", at: "2026-12-01T09:00:00Z" },
                { actor: "carol", roomID: "r1", at: "2026-12-01T09:01:00Z" },
                { actor: "dave", roomID: "r2", at: "2026-12-01T09:02:00Z" },
              ],
              createdAt: "2026-11-15T10:00:00Z",
              updatedAt: "2026-12-01T09:02:00Z",
            },
          ],
        });
      }
      return jsonResp({ repositories: ["Smana/maku"] });
    });

    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku");

    expect(app.querySelector(".lessons-cap-notice")?.textContent).toBe(
      "3 active lessons did not fit in the last run. Stop or codify some.",
    );

    const cards = app.querySelectorAll(".lesson-card");
    expect(cards).toHaveLength(2);
    expect(cards[0].querySelector(".lesson-id")?.textContent).toBe("L-2");
    expect(cards[0].textContent).toContain("Suspended: 3 people marked it not relevant");
    expect(cards[0].querySelector(".lesson-votes")?.textContent).toContain("alice (r1)");
    expect(cards[0].querySelector('button[data-act="resume-lesson"]')).not.toBeNull();

    expect(cards[1].querySelector(".lesson-id")?.textContent).toBe("L-1");
    expect(cards[1].querySelector(".lesson-ready")?.textContent).toBe("ready to codify");

    const codifyBtn = cards[1].querySelector<HTMLButtonElement>('button[data-act="codify-lesson"]')!;
    expect(codifyBtn).not.toBeNull();
    codifyBtn.click();

    await vi.waitFor(() => expect(app.querySelector(".lesson-pr-link")?.getAttribute("href")).toBe("https://github.com/Smana/maku/pull/42"));
    expect(app.querySelector(".lesson-pr-link")?.textContent).toBe("PR #42");
  });

  it("shows a loading skeleton immediately and fetches repositories and lessons in parallel when ?repo= is set", async () => {
    let resolveRepos!: (r: Response) => void;
    let resolveLessons!: (r: Response) => void;
    const seen: string[] = [];
    const get = vi.fn((url: string) => {
      seen.push(url);
      if (url === "/api/handoffs/repositories") return new Promise<Response>((res) => { resolveRepos = res; });
      if (url.startsWith("/api/lessons")) return new Promise<Response>((res) => { resolveLessons = res; });
      return Promise.resolve(jsonResp({}, 404));
    });
    const app = document.createElement("div");
    const done = mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku");
    // Skeleton is visible immediately and both requests are in flight together.
    expect(app.querySelector(".lessons-content .skeleton")).not.toBeNull();
    expect(seen).toContain("/api/handoffs/repositories");
    expect(seen.filter((u) => u.startsWith("/api/lessons"))).toHaveLength(1);
    resolveRepos(jsonResp({ repositories: ["Smana/maku", "Smana/other"] }));
    resolveLessons(jsonResp({
      enabled: true,
      repository: "Smana/maku",
      viewer: { canTeach: false, canStop: false, canResume: false },
      lessons: [],
      omittedLastRun: 0,
    }));
    await done;
    expect(app.querySelector(".lessons-content .skeleton")).toBeNull();
    expect(seen.filter((u) => u.startsWith("/api/lessons"))).toHaveLength(1);
    expect(app.textContent).toContain("No lessons yet");
  });

  it("selects the listed repository when ?repo= differs only in case", async () => {
    const get = vi.fn(async (url: string) => {
      if (url === "/api/handoffs/repositories") {
        return jsonResp({ repositories: ["smana/cloud-native-ref", "smana/maku"] });
      }
      if (url.startsWith("/api/lessons")) {
        return jsonResp({
          enabled: true,
          repository: "smana/cloud-native-ref",
          viewer: { canTeach: false, canStop: false, canResume: false },
          lessons: [],
          omittedLastRun: 0,
        });
      }
      return jsonResp({}, 404);
    });
    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/cloud-native-ref");

    const select = app.querySelector<HTMLSelectElement>('select[name="repository"]')!;
    expect(select.value).toBe("smana/cloud-native-ref");
    expect([...select.options].map((o) => o.value)).toEqual(["smana/cloud-native-ref", "smana/maku"]);
  });

  it("shows the tab strip with Lessons selected by default", async () => {
    const get = vi.fn(async (url: string) =>
      url.startsWith("/api/lessons")
        ? jsonResp({ enabled: true, repository: "smana/maku", viewer: { canTeach: false, canStop: false, canResume: false }, lessons: [] })
        : jsonResp({ repositories: ["Smana/maku"] }),
    );
    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku");
    expect(app.querySelector('nav.section-nav a[aria-current="page"]')?.textContent).toBe("Lessons");
    // The tabs sit on the header band, between the header and main, as Policies' do.
    expect(app.querySelector("nav.section-nav")?.previousElementSibling?.tagName).toBe("HEADER");
    expect(app.querySelector("main nav.section-nav")).toBeNull();
    expect(app.querySelector('a[href="/learning?repo=Smana%2Fmaku&tab=skills"]')).not.toBeNull();
  });
});

// Trial 2: a factory that lists no served repository leaves the picker the rooms' repositories,
// as GET /api/handoffs/repositories promises, on both the Lessons and the Skills tabs.
describe("repository picker fallback", () => {
  for (const tab of ["lessons", "skills"]) {
    it(`offers the rooms' repositories on the ${tab} tab when the served list is empty`, async () => {
      const get = vi.fn(async (url: string) => {
        if (url === "/api/handoffs/repositories") return jsonResp({ repositories: [] });
        if (url === "/api/rooms") {
          return jsonResp([
            { id: "aaaaaaaa", repository: "Smana/maku" },
            { id: "bbbbbbbb", repository: "smana/MAKU" },
            { id: "cccccccc", repository: "Acme/site" },
            { id: "dddddddd" },
          ]);
        }
        if (url.startsWith("/api/skills")) return jsonResp({ enabled: true, repository: "Acme/site", viewer: {}, skills: [] });
        if (url.startsWith("/api/lessons")) return jsonResp({ enabled: true, repository: "Acme/site", viewer: {}, lessons: [], omittedLastRun: 0 });
        return jsonResp({}, 404);
      });
      const app = document.createElement("div");
      await mountLessonsPage(app, get as unknown as typeof fetch, tab === "skills" ? "?tab=skills" : "");
      const select = app.querySelector<HTMLSelectElement>('select[name="repository"]')!;
      await vi.waitFor(() => expect([...select.options].map((o) => o.value).filter(Boolean)).toEqual(["Acme/site", "Smana/maku"]));
      expect(get).toHaveBeenCalledWith("/api/rooms", expect.anything());
    });
  }

  it("does not read the rooms when the served list has repositories", async () => {
    const get = vi.fn(async (url: string) => {
      if (url === "/api/handoffs/repositories") return jsonResp({ repositories: ["Smana/maku"] });
      if (url.startsWith("/api/lessons")) return jsonResp({ enabled: true, repository: "Smana/maku", viewer: {}, lessons: [], omittedLastRun: 0 });
      return jsonResp({}, 404);
    });
    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "");
    expect(get.mock.calls.map((c) => c[0])).not.toContain("/api/rooms");
  });
});

describe("Codify into a skill", () => {
  it("files one request naming the selected lessons", async () => {
    const posted: any[] = [];
    const get = vi.fn(async (url: string, init?: RequestInit) => {
      if (url.startsWith("/api/lessons")) {
        return jsonResp({
          enabled: true, repository: "Smana/maku",
          viewer: { canTeach: true, canStop: true, canResume: true, canCodify: true },
          lessons: [
            { id: "L-3", number: 3, version: 1, text: "Run task chart:check", state: "active", class: "docs" },
            { id: "L-7", number: 7, version: 1, text: "Bump the chart version", state: "active", class: "docs" },
          ],
          omittedLastRun: 0,
        });
      }
      if (url === "/api/handoffs/repositories") return jsonResp({ repositories: ["Smana/maku"] });
      if (init?.body) posted.push({ url, body: JSON.parse(String(init.body)) });
      if (url === "/api/handoffs") return jsonResp({ id: "h1", ready: true });
      if (url === "/api/handoffs/h1/check") return jsonResp({ id: "h1", hash: "abc", canStart: true });
      if (url === "/api/handoffs/h1/start") return jsonResp({ issue: 12, url: "https://github.com/Smana/maku/issues/12" });
      return jsonResp({}, 404);
    });
    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku");

    const codify = app.querySelector<HTMLButtonElement>('button[data-act="codify-into-skill"]')!;
    expect(codify.disabled).toBe(true);
    for (const box of app.querySelectorAll<HTMLInputElement>('input[data-act="select-lesson"]')) box.click();
    expect(codify.disabled).toBe(false);
    codify.click();

    const form = app.querySelector<HTMLFormElement>('form[data-act="skill-request"]')!;
    expect(form.textContent).toContain("L-3, L-7");
    form.querySelector("textarea")!.value = "How to change a chart";
    form.dispatchEvent(new Event("submit", { cancelable: true }));
    await vi.waitFor(() => expect(posted.length).toBe(3));
    expect(posted[0].body.issues[0].body.startsWith("skill: generate How to change a chart\nlessons: L-3 L-7")).toBe(true);

    // A second click keeps the open form and what was typed.
    const again = app.querySelector<HTMLButtonElement>('button[data-act="codify-into-skill"]')!;
    form.querySelector("textarea")!.value = "typed";
    again.click();
    expect(app.querySelector('form[data-act="skill-request"]')).toBe(form);
    expect(form.querySelector("textarea")!.value).toBe("typed");
  });

  it("offers no selection to a viewer who cannot codify", async () => {
    const get = vi.fn(async (url: string) => {
      if (url.startsWith("/api/lessons")) {
        return jsonResp({
          enabled: true, repository: "Smana/maku",
          viewer: { canTeach: false, canStop: false, canResume: false, canCodify: false },
          lessons: [{ id: "L-3", number: 3, version: 1, text: "Run task chart:check", state: "active", class: "docs" }],
          omittedLastRun: 0,
        });
      }
      if (url === "/api/handoffs/repositories") return jsonResp({ repositories: ["Smana/maku"] });
      return jsonResp({}, 404);
    });
    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku");
    expect(app.querySelector('input[data-act="select-lesson"]')).toBeNull();
    expect(app.querySelector('button[data-act="codify-into-skill"]')).toBeNull();
  });
});
