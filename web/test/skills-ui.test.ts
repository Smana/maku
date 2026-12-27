// SPDX-License-Identifier: Apache-2.0

// The design audit's fixes on the Skills tab: the state pills, the headings and the stop form.

import { describe, expect, it, vi } from "vitest";
import { mountSkills } from "./skills-page";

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

describe("the Skills tab", () => {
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
    await mountSkills(app, get as unknown as typeof fetch);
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
    await mountSkills(app, get as unknown as typeof fetch);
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
    await mountSkills(app, get as unknown as typeof fetch);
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
    await mountSkills(app, get as unknown as typeof fetch, "chart-check");
    const doc = app.querySelector<HTMLElement>("article.skill-doc")!;
    expect(doc.getAttribute("aria-label")).toBe("SKILL.md of chart-check");
    expect(doc.querySelector(".md")?.textContent).toBe("Run it.");
    expect(app.querySelector("pre.skill-text")).toBeNull();
  });
});
