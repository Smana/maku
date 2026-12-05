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

  it("says under the list's heading where skills are written and that runs only read them", async () => {
    const get = fetcher({ enabled: true, repository: "Smana/maku", viewer: { canStop: false, canResume: false }, skills: [skill()] });
    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills");
    const intro = app.querySelector(".skills-heading + p.skills-intro");
    expect(intro?.textContent).toBe("Skills are written in the repository's .agents/skills/ folder. Runs read them. A skill request's run proposes a new one as a pull request.");
    expect(intro?.querySelector("code")?.textContent).toBe(".agents/skills/");
  });

  it("offers Request a skill to a writer, in the list and when there are no skills yet, and not to a reader", async () => {
    for (const skills of [[skill()], []]) {
      const writer = document.createElement("div");
      await mountLessonsPage(writer, fetcher({ enabled: true, repository: "Smana/maku", viewer: { canStop: true, canResume: true }, skills }) as unknown as typeof fetch,
        "?repo=Smana/maku&tab=skills");
      const req = writer.querySelector<HTMLButtonElement>('.skills-header button[data-act="request-skill"]');
      expect(req).not.toBeNull();
      expect(writer.querySelector(".skills-header .skills-intro")).not.toBeNull();
      req!.click();
      expect(writer.querySelector('form[data-act="skill-request"]')).not.toBeNull();

      const reader = document.createElement("div");
      await mountLessonsPage(reader, fetcher({ enabled: true, repository: "Smana/maku", viewer: { canStop: false, canResume: false }, skills }) as unknown as typeof fetch,
        "?repo=Smana/maku&tab=skills");
      expect(reader.querySelector(".skills-header")).not.toBeNull();
      expect(reader.querySelector('button[data-act="request-skill"]')).toBeNull();
    }
  });

  const SKILL_MD = [
    "---", "name: module-interface", "description: Shape a Go package's exported surface.", "metadata:", "  maku-roles: \"implementer tester\"", "---", "",
    "# Module interface", "", "Keep the surface small.", "", "## Steps", "", "1. Read the package comment.", "2. Run `task check`.", "",
    "```go", "func New() *T", "```", "", "<script>alert(1)</script><img src=x onerror=alert(1)> stays text.",
  ].join("\n");

  function detailFetcher(over: Record<string, unknown> = {}, text = SKILL_MD) {
    return vi.fn(async (url: string) => {
      if (url.startsWith("/api/skills/Smana/maku/module-interface")) {
        return jsonResp({ enabled: true, repository: "Smana/maku", commit: "0123456789abcdef", viewer: { canStop: true, canResume: true },
          skill: skill({ name: "module-interface", roles: ["implementer", "tester"], ...over }), text,
          runs: [{ runID: "aaaaaaaa", roomID: "4qfrg7kc", role: "implementer", commit: "0123456", at: "2026-12-20T10:00:00Z" }],
          history: [], links: { file: "https://github.com/Smana/maku/blob/0123456/.agents/skills/module-interface/SKILL.md", history: "https://github.com/Smana/maku/commits/HEAD/.agents/skills/module-interface" } });
      }
      if (url === "/api/handoffs/repositories") return jsonResp({ repositories: ["Smana/maku"] });
      return jsonResp({}, 404);
    });
  }

  async function openDetail(get: ReturnType<typeof detailFetcher>) {
    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills&skill=module-interface");
    return app;
  }

  it("takes the front matter off the body and shows name, roles, pinned commit and size in a details panel", async () => {
    const app = await openDetail(detailFetcher());
    const doc = app.querySelector("article.skill-doc") as HTMLElement;
    expect(doc.querySelector(".md")?.textContent).not.toContain("maku-roles");
    expect(doc.querySelector(".md")?.textContent).not.toMatch(/^---/);
    const meta = doc.querySelector("dl.skill-meta")?.textContent ?? "";
    expect(meta).toContain("module-interface");
    expect(meta).toContain("implementer");
    expect(meta).toContain("tester");
    expect(meta).toContain("0123456");
    expect(meta).not.toContain("0123456789");
    expect(meta).toContain("1.2 KiB · 2 files");
  });

  it("renders SKILL.md as markdown under the skill's heading, with no raw markup left", async () => {
    const app = await openDetail(detailFetcher());
    const md = app.querySelector("article.skill-doc .md") as HTMLElement;
    // The file's h1 and h2 sit under the page's h1 and the skill's h2.
    expect(md.querySelector("h3")?.textContent).toBe("Module interface");
    expect(md.querySelector("h4")?.textContent).toBe("Steps");
    expect(md.querySelector("h1, h2")).toBeNull();
    expect(md.querySelectorAll("ol > li")).toHaveLength(2);
    expect((md.querySelector("ol") as HTMLOListElement).start).toBe(1); // no start attribute: the list counts from 1, not 0
    expect(md.querySelector("p code")?.textContent).toBe("task check");
    expect(md.querySelector("pre > code")?.textContent).toContain("func New() *T");
    expect(md.textContent).not.toContain("##");
    expect(app.querySelector("pre.skill-text")).toBeNull();
  });

  it("keeps a script or raw HTML in SKILL.md inert text", async () => {
    const app = await openDetail(detailFetcher());
    expect(app.querySelector("script")).toBeNull();
    expect(app.querySelector(".skill-doc img")).toBeNull();
    expect(app.querySelector(".skill-doc .md")?.textContent).toContain("<script>alert(1)</script>");
  });

  it("keeps the whole text when the front matter has no closing line", async () => {
    const app = await openDetail(detailFetcher({}, "---\nname: module-interface\nRun it."));
    expect(app.querySelector(".skill-doc .md")?.textContent).toContain("name: module-interface");
  });

  it("links each run as its room, with the role beside it, and offers Stop and the GitHub links", async () => {
    const app = await openDetail(detailFetcher());
    const run = app.querySelector(".skill-runs a") as HTMLAnchorElement;
    expect(run.textContent).toBe("Room 4qfrg7kc");
    expect(run.getAttribute("href")).toBe("/r/4qfrg7kc");
    expect(app.querySelector(".skill-run-meta")?.textContent).toContain("implementer");
    expect(app.querySelector('.skill-summary button[data-act="stop-skill"]')).not.toBeNull();
    expect(app.querySelector('nav.breadcrumb a')?.textContent).toBe("All skills");
    expect(app.querySelector('a[data-act="edit-on-github"]')?.getAttribute("href")).toContain("/blob/0123456/");
    expect(app.querySelector("textarea.skill-editor")).toBeNull(); // no in-browser editing (D17)
    expect(app.querySelector(".skill-stats")?.textContent).toContain("Offered12");
  });

  it("offers Resume, not Stop, on a stopped skill's page", async () => {
    const app = await openDetail(detailFetcher({ state: "stopped", stoppedBy: "bob" }));
    expect(app.querySelector('button[data-act="resume-skill"]')).not.toBeNull();
    expect(app.querySelector('button[data-act="stop-skill"]')).toBeNull();
  });
});
