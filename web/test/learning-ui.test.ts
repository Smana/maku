// SPDX-License-Identifier: Apache-2.0

// The design audit's fixes on /learning: the default tab, the race guard, the error and empty
// cards, the labelled repository row, the skills' state pills, and the headings.

import { describe, expect, it, vi } from "vitest";
import { mountLessonsPage } from "../src/lessons";

function jsonResp(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

const skill = (over: Record<string, unknown> = {}) => ({
  name: "chart-check", description: "Check charts before handoff.", roles: ["implementer"], state: "offered",
  onDefaultBranch: true, skillMDSize: 1200, fileCount: 2, files: [], offered: 3, loaded: 1,
  lastLoad: "2026-12-20T10:00:00Z", neverLoaded: false, ...over,
});

const list = (repo: string, skills: unknown[], viewer = { canStop: true, canResume: true }) =>
  ({ enabled: true, repository: repo, commit: "0123456789abcdef", viewer, skills });

describe("Learning's default tab", () => {
  it("opens on Skills when no tab is asked for and the install has skills but no lessons", async () => {
    const get = vi.fn(async (url: string) => {
      if (url === "/api/install") return jsonResp({ unsafe: [], capabilities: { learning: false, skills: true } });
      if (url.startsWith("/api/lessons")) return jsonResp({ enabled: false });
      if (url.startsWith("/api/skills?")) return jsonResp(list("Smana/maku", [skill()]));
      if (url === "/api/handoffs/repositories") return jsonResp({ repositories: ["Smana/maku"] });
      return jsonResp({}, 404);
    });
    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku");
    await vi.waitFor(() => expect(app.querySelector('nav.section-nav a[aria-current="page"]')?.textContent).toBe("Skills"));
    await vi.waitFor(() => expect(app.querySelectorAll(".skill-row")).toHaveLength(1));
    expect(app.querySelector<HTMLElement>(".lessons-controls")?.hidden).toBe(false);
  });

  it("stays on the Lessons-off card when the Lessons tab is asked for", async () => {
    const get = vi.fn(async (url: string) =>
      url === "/api/install" ? jsonResp({ unsafe: [], capabilities: { learning: false, skills: true } }) : jsonResp({ enabled: false }));
    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=lessons");
    await new Promise((r) => setTimeout(r, 0));
    expect(app.querySelector(".lessons-off h2")?.textContent).toBe("Lessons are off");
    expect(get.mock.calls.some(([u]) => String(u).startsWith("/api/skills"))).toBe(false);
  });
});

describe("the Skills tab", () => {
  it("drops a slower, older repository's list once another repository is picked", async () => {
    const pending: Record<string, (r: Response) => void> = {};
    const get = vi.fn((url: string) => {
      if (url === "/api/handoffs/repositories") return Promise.resolve(jsonResp({ repositories: ["Smana/a", "Smana/b"] }));
      if (url.startsWith("/api/skills?")) {
        const repo = new URLSearchParams(url.split("?")[1]).get("repo")!;
        return new Promise<Response>((res) => { pending[repo] = res; });
      }
      return Promise.resolve(jsonResp({}, 404));
    });
    const app = document.createElement("div");
    const mounted = mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/a&tab=skills");
    await vi.waitFor(() => expect(pending["smana/a"]).toBeDefined());
    const select = app.querySelector<HTMLSelectElement>('select[name="repository"]')!;
    select.value = "smana/b";
    select.dispatchEvent(new Event("change"));
    await vi.waitFor(() => expect(pending["smana/b"]).toBeDefined());
    pending["smana/b"](jsonResp(list("Smana/b", [skill({ name: "from-b" })])));
    await vi.waitFor(() => expect(app.querySelector(".skill-row h3")?.textContent).toBe("from-b"));
    pending["smana/a"](jsonResp(list("Smana/a", [skill({ name: "from-a" })])));
    await mounted;
    await new Promise((r) => setTimeout(r, 0));
    expect([...app.querySelectorAll(".skill-row h3")].map((h) => h.textContent)).toEqual(["from-b"]);
  });

  it("shows a failed load as a card with an h2 and Retry, and keeps a mistyped repository out of the select", async () => {
    let fail = true;
    const get = vi.fn(async (url: string) => {
      if (url === "/api/handoffs/repositories") return jsonResp({ repositories: ["Smana/maku"] });
      if (url.startsWith("/api/skills?repo=smana%2Fnope")) {
        return fail ? jsonResp({ code: "unknown_repository", message: "Smana/nope is not a repository this broker knows." }, 404)
          : jsonResp(list("Smana/nope", [skill()]));
      }
      if (url.startsWith("/api/skills?")) return jsonResp(list("Smana/maku", [skill()]));
      return jsonResp({}, 404);
    });
    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills");
    const input = app.querySelector<HTMLInputElement>('input[name="repoManual"]')!;
    input.value = "Smana/nope";
    app.querySelector<HTMLFormElement>("form.lessons-repo-manual")!.dispatchEvent(new Event("submit", { cancelable: true }));

    await vi.waitFor(() => expect(app.querySelector(".lessons-error h2")?.textContent).toBe("Couldn't load skills for smana/nope"));
    expect(app.querySelector(".lessons-error")?.textContent).toContain("Smana/nope is not a repository this broker knows.");
    const options = () => [...app.querySelectorAll<HTMLOptionElement>('select[name="repository"] option')].map((o) => o.value);
    // The mistyped repository stays out; the select falls back to its disabled placeholder.
    expect(options()).toEqual(["", "smana/maku"]);
    expect(app.querySelector<HTMLSelectElement>('select[name="repository"]')!.value).toBe("");

    fail = false;
    app.querySelector<HTMLButtonElement>('.lessons-error button[data-act="retry"]')!.click();
    await vi.waitFor(() => expect(app.querySelectorAll(".skill-row")).toHaveLength(1));
  });

  it("adds a typed repository to the select once it loads", async () => {
    const get = vi.fn(async (url: string) => {
      if (url === "/api/handoffs/repositories") return jsonResp({ repositories: ["Smana/maku"] });
      if (url.startsWith("/api/skills?")) return jsonResp(list("x", [skill()]));
      return jsonResp({}, 404);
    });
    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills");
    app.querySelector<HTMLInputElement>('input[name="repoManual"]')!.value = "Smana/other";
    app.querySelector<HTMLFormElement>("form.lessons-repo-manual")!.dispatchEvent(new Event("submit", { cancelable: true }));
    const select = app.querySelector<HTMLSelectElement>('select[name="repository"]')!;
    await vi.waitFor(() => expect([...select.options].map((o) => o.value)).toEqual(["smana/maku", "smana/other"]));
    expect(select.value).toBe("smana/other");
  });

  it("labels the typed repository field and asks to pick a repository when none is known", async () => {
    const get = vi.fn(async (url: string) =>
      url === "/api/handoffs/repositories" ? jsonResp({ repositories: [] }) : jsonResp({}, 404));
    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?tab=skills");

    const label = [...app.querySelectorAll("label")].find((l) => l.querySelector("span")?.textContent === "Other repository");
    expect(label?.querySelector('input[name="repoManual"]')?.getAttribute("placeholder")).toBe("owner/name");
    expect(app.querySelector('form.lessons-repo-manual button[type="submit"]')?.textContent).toBe("Open");
    expect(app.querySelector(".lessons-empty h2")?.textContent).toBe("Pick a repository");
    expect(get.mock.calls.some(([u]) => String(u).startsWith("/api/skills"))).toBe(false);
  });

  it("gives each skill a state pill, word and tone, with the sentence beside it", async () => {
    const get = vi.fn(async (url: string) => {
      if (url === "/api/handoffs/repositories") return jsonResp({ repositories: ["Smana/maku"] });
      if (url.startsWith("/api/skills?")) {
        return jsonResp(list("Smana/maku", [
          skill({ name: "on" }),
          skill({ name: "off", state: "stopped", stoppedBy: "bob", stopReason: "wrong" }),
          skill({ name: "big", state: "refused", refusal: "skill_too_large" }),
        ]));
      }
      return jsonResp({}, 404);
    });
    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills");
    const pills = [...app.querySelectorAll<HTMLElement>(".skill-row .skill-head .state-pill")].map((p) => [p.textContent, p.dataset.tone]);
    expect(pills).toEqual([["Offered", "ok"], ["Stopped", "bad"], ["Not offered", "warn"]]);
    expect(app.querySelectorAll(".skill-row p.skill-state")).toHaveLength(3);
  });

  it("opens the list with an h2 naming the repository and commit, under the page's h1", async () => {
    const get = vi.fn(async (url: string) => {
      if (url === "/api/handoffs/repositories") return jsonResp({ repositories: ["Smana/maku"] });
      if (url.startsWith("/api/skills?")) return jsonResp(list("Smana/maku", [skill()]));
      return jsonResp({}, 404);
    });
    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills");
    const levels = [...app.querySelectorAll("h1, h2, h3")].map((h) => Number(h.tagName[1]));
    for (let i = 1; i < levels.length; i++) expect(levels[i] - levels[i - 1]).toBeLessThanOrEqual(1);
    expect(app.querySelector("h2.skills-heading")?.textContent).toBe("Skills on Smana/maku · 0123456");
    expect(app.querySelector("h2.skills-heading code")?.textContent).toBe("0123456");
    expect(app.querySelector(".lessons-notice")?.getAttribute("role")).toBe("status");
  });

  it("gives the stop form a visible reason label and a ghost destructive Stop now", async () => {
    const get = vi.fn(async (url: string) => {
      if (url === "/api/handoffs/repositories") return jsonResp({ repositories: ["Smana/maku"] });
      if (url.startsWith("/api/skills?")) return jsonResp(list("Smana/maku", [skill()]));
      return jsonResp({}, 404);
    });
    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills");
    app.querySelector<HTMLButtonElement>('button[data-act="stop-skill"]')!.click();
    const form = app.querySelector('form[data-act="stop-skill-reason"]')!;
    const label = [...form.querySelectorAll("label")].find((l) => l.querySelector("span")?.textContent === "Reason, shown to everyone");
    expect(label?.querySelector("textarea[name=reason]")).not.toBeNull();
    const go = form.querySelector<HTMLButtonElement>('button[type="submit"]')!;
    expect(go.textContent).toBe("Stop now");
    expect(go.className).toBe("deny");
  });

  it("names a skill's SKILL.md as a document, not a scroller the keyboard must reach", async () => {
    const get = vi.fn(async (url: string) => {
      // The page asks for the repository as the picker spells it, lower case (repository.ts).
      if (url.startsWith("/api/skills/smana/maku/chart-check")) {
        return jsonResp({ enabled: true, repository: "Smana/maku", commit: "0123456", viewer: { canStop: false, canResume: false },
          skill: skill(), text: "Run it.", runs: [], history: [], links: { history: "https://github.com/Smana/maku/commits/HEAD" } });
      }
      if (url === "/api/handoffs/repositories") return jsonResp({ repositories: ["Smana/maku"] });
      return jsonResp({}, 404);
    });
    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills&skill=chart-check");
    const doc = app.querySelector<HTMLElement>("article.skill-doc")!;
    expect(doc.getAttribute("aria-label")).toBe("SKILL.md of chart-check");
    expect(doc.querySelector(".md")?.textContent).toBe("Run it.");
    expect(app.querySelector("pre.skill-text")).toBeNull();
  });
});
