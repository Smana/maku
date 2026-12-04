// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it, vi } from "vitest";
import { mountLessonsPage } from "../src/lessons";

function jsonResp(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

const skill = (over: Record<string, unknown> = {}) => ({
  name: "chart-check", description: "Check charts before handoff.", roles: ["implementer"], state: "offered",
  onDefaultBranch: true, skillMDSize: 1200, fileCount: 2, files: [{ path: "scripts/run.sh", size: 40 }],
  offered: 12, loaded: 7, lastLoad: "2026-12-20T10:00:00Z", neverLoaded: false, ...over,
});

function fetcher(list: unknown, onPost?: (url: string, body: string) => Response) {
  return vi.fn(async (url: string, init?: RequestInit) => {
    if (init?.method === "POST" && onPost) return onPost(url, String(init.body));
    if (url.startsWith("/api/skills?")) return jsonResp(list);
    if (url === "/api/handoffs/repositories") return jsonResp({ repositories: ["Smana/maku"] });
    return jsonResp({}, 404);
  });
}

describe("Skills tab", () => {
  it("shows the tab strip with Skills selected and lists each skill's offered, loaded and last load", async () => {
    const get = fetcher({ enabled: true, repository: "Smana/maku", commit: "0123456", viewer: { canStop: false, canResume: false },
      skills: [skill(), skill({ name: "idle", offered: 25, loaded: 0, lastLoad: null, neverLoaded: true })] });
    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills");

    expect(app.querySelector('nav.section-nav a[aria-current="page"]')?.textContent).toBe("Skills");
    const rows = app.querySelectorAll(".skill-row");
    expect(rows).toHaveLength(2);
    expect(rows[0].textContent).toContain("Offered 12");
    expect(rows[0].textContent).toContain("Loaded 7");
    expect(rows[1].querySelector(".skill-flag")?.textContent).toBe("Never loaded");
    expect(app.querySelector(".lessons-content")?.textContent).not.toMatch(/success|cost|verdict/i);
    expect(app.querySelector('button[data-act="stop-skill"]')).toBeNull();
  });

  it("shows each refusal's rule, a stopped skill's who, when and why, and a stopped skill gone from the branch", async () => {
    const get = fetcher({ enabled: true, repository: "Smana/maku", viewer: { canStop: true, canResume: true }, skills: [
      skill({ name: "big", state: "refused", refusal: "skill_md_too_large" }),
      skill({ name: "leaky", state: "refused", refusal: "secret_found" }),
      skill({ name: "chart-check", state: "stopped", stoppedBy: "bob", stoppedAt: "2026-12-21T09:00:00Z", stopReason: "<b>wrong</b> target" }),
      skill({ name: "gone", state: "stopped", stoppedBy: "bob", stopReason: "removed", onDefaultBranch: false, skillMDSize: 0, fileCount: 0, files: [] }),
    ] });
    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills");

    expect(app.textContent).toContain("Not offered: SKILL.md is over 32 KiB");
    expect(app.textContent).toContain("Not offered: its SKILL.md or description looks like it holds a secret");
    expect(app.textContent).toContain("Stopped by bob");
    expect(app.querySelector("b")).toBeNull(); // the reason is text, not HTML
    expect(app.textContent).toContain("<b>wrong</b> target");
    expect(app.textContent).toContain("No longer on the default branch");
    expect(app.querySelectorAll('button[data-act="resume-skill"]')).toHaveLength(2);
  });

  it("ends a stop line with a full stop, not a colon, when the stop has no reason", async () => {
    const get = fetcher({ enabled: true, repository: "Smana/maku", viewer: { canStop: true, canResume: true }, skills: [
      skill({ name: "chart-check", state: "stopped", stoppedBy: "bob" }),
    ] });
    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills");
    const line = app.querySelector(".skill-state")?.textContent ?? "";
    expect(line).toMatch(/^Stopped by bob\.$/);
  });

  it("asks for a reason, posts the stop and reloads", async () => {
    let posted = "";
    const get = fetcher({ enabled: true, repository: "Smana/maku", viewer: { canStop: true, canResume: true }, skills: [skill()] },
      (_url, body) => { posted = body; return jsonResp({ skill: { name: "chart-check", state: "stopped" } }); });
    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills");

    (app.querySelector('button[data-act="stop-skill"]') as HTMLButtonElement).click();
    const form = app.querySelector('form[data-act="stop-skill-reason"]') as HTMLFormElement;
    expect(form).not.toBeNull();
    (form.querySelector("textarea") as HTMLTextAreaElement).value = "Runs the wrong target.";
    form.dispatchEvent(new Event("submit", { cancelable: true }));
    await vi.waitFor(() => expect(posted).toContain('"action":"stop"'));
    expect(posted).toContain("Runs the wrong target.");
    await vi.waitFor(() => expect(get.mock.calls.filter(([u]) => String(u).startsWith("/api/skills?")).length).toBe(2));
  });

  it("shows Skills need the factory when disabled", async () => {
    const get = fetcher({ enabled: false });
    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills");
    expect(app.textContent).toContain("Skills need the factory");
  });

  it("opens a skill's detail with its text as text, its runs as room links, and GitHub links", async () => {
    const get = vi.fn(async (url: string) => {
      if (url.startsWith("/api/skills/Smana/maku/chart-check")) {
        return jsonResp({ enabled: true, repository: "Smana/maku", commit: "0123456", viewer: { canStop: true, canResume: true },
          skill: skill(), text: "---\nname: chart-check\n---\n<script>x</script>Run it.",
          runs: [{ runID: "aaaaaaaa", roomID: "bbbbbbbb", role: "implementer", commit: "0123456", at: "2026-12-20T10:00:00Z" }],
          history: [], links: { file: "https://github.com/Smana/maku/blob/0123456/.agents/skills/chart-check/SKILL.md", history: "https://github.com/Smana/maku/commits/HEAD/.agents/skills/chart-check" } });
      }
      if (url === "/api/handoffs/repositories") return jsonResp({ repositories: ["Smana/maku"] });
      return jsonResp({}, 404);
    });
    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills&skill=chart-check");

    expect(app.querySelector("pre.skill-text")?.textContent).toContain("<script>x</script>Run it.");
    expect(app.querySelector("script")).toBeNull();
    expect(app.querySelector('a[href="/r/bbbbbbbb"]')).not.toBeNull();
    expect(app.querySelector('a[data-act="edit-on-github"]')?.getAttribute("href")).toContain("/blob/0123456/");
    expect(app.querySelector("textarea.skill-editor")).toBeNull(); // no in-browser editing (D17)
  });
});
