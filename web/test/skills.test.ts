// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it, vi } from "vitest";
import { mountLessonsPage } from "../src/lessons";
import { renderSkillsTab } from "../src/skills";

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
    // The outcome line's own words may show (D41); a score, a rate or a cost may not.
    expect(app.querySelector(".lessons-content")?.textContent).not.toMatch(/success|cost|%|score/i);
    expect(app.querySelector('button[data-act="stop-skill"]')).toBeNull();
  });

  it("shows each skill's outcome line as served, with no score", async () => {
    const get = fetcher({ enabled: true, repository: "Smana/maku", viewer: { canStop: false, canResume: false }, skills: [
      skill({ outcome: "30 days: not enough runs yet (2)" }),
      skill({ name: "busy", outcome: "30 days: loaded in 5 tasks: 4 merged, 3 without a revision, first review approve in 3 of 4 · offered, not loaded, in 5: 2 merged, 1 without a revision, first review approve in 1 of 2" }),
    ] });
    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills");
    const lines = [...app.querySelectorAll(".skill-row .skill-outcome")].map((p) => p.textContent);
    expect(lines[0]).toBe("30 days: not enough runs yet (2)");
    expect(lines[1]).toContain("first review approve");
    expect(app.querySelector(".lessons-content")?.textContent).not.toMatch(/success|cost|%|score/i);
  });

  it("puts the Recommended section above the list, and on the empty state", async () => {
    const recs = { enabled: true, viewer: { maintainer: false }, findMore: { configured: false },
      cards: [{ key: "ci_check:lint", rule: "ci_check", suggestion: "A skill for lint", model: false, removal: false,
        evidence: [{ id: "check", label: "Check: <b>lint</b>" }], ids: ["room:3kq7x2ma"], prompt: "Write one Agent Skill" }] };
    for (const skills of [[skill()], []]) {
      const get = vi.fn(async (url: string) => {
        if (url.startsWith("/api/skills/recommendations?")) return jsonResp(recs);
        if (url.startsWith("/api/skills?")) return jsonResp({ enabled: true, repository: "Smana/maku", viewer: { canStop: false, canResume: false }, skills });
        return jsonResp({}, 404);
      });
      const app = document.createElement("div");
      await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills");
      const content = app.querySelector(".lessons-content") as HTMLElement;
      const section = content.querySelector("section.skills-recommended") as HTMLElement;
      expect(section).not.toBeNull();
      expect(content.firstElementChild).toBe(section);
      expect(section.querySelector("b")).toBeNull();
      expect(section.textContent).toContain("Check: <b>lint</b>");
    }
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
    expect(app.textContent).toContain("Stopped by @bob");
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
    expect(line).toMatch(/^Stopped by @bob\.$/);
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

  it("re-renders the list with Stopped and Resume after stopping, and back to Offered and Stop after resuming", async () => {
    let cur = skill();
    const get = vi.fn(async (url: string, init?: RequestInit) => {
      if (init?.method === "POST") {
        const body = JSON.parse(String(init.body)) as { action: string; reason: string };
        if (body.action === "stop") {
          cur = skill({ state: "stopped", stoppedBy: "bob", stopReason: body.reason });
        } else if (body.action === "resume") {
          cur = skill({ state: "offered" });
        }
        return jsonResp({ skill: cur });
      }
      if (url.startsWith("/api/skills/recommendations?")) return jsonResp({ enabled: false });
      if (url.startsWith("/api/skills?")) return jsonResp({ enabled: true, repository: "Smana/maku", viewer: { canStop: true, canResume: true }, skills: [cur] });
      if (url === "/api/handoffs/repositories") return jsonResp({ repositories: ["Smana/maku"] });
      return jsonResp({}, 404);
    });
    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills");

    expect(app.querySelector(".skill-row .state-pill")?.textContent).toBe("Offered");
    const stopBtn = app.querySelector<HTMLButtonElement>('button[data-act="stop-skill"]')!;
    expect(stopBtn.textContent).toBe("Stop");
    expect(stopBtn.getAttribute("aria-label")).toBe("Stop chart-check");
    stopBtn.click();

    const form = app.querySelector<HTMLFormElement>('form[data-act="stop-skill-reason"]')!;
    form.querySelector<HTMLTextAreaElement>("textarea")!.value = "Wrong target.";
    form.dispatchEvent(new Event("submit", { cancelable: true }));

    await vi.waitFor(() => expect(app.querySelector('button[data-act="resume-skill"]')).not.toBeNull());
    expect(app.querySelector(".skill-row .state-pill")?.textContent).toBe("Stopped");
    expect(app.querySelector('button[data-act="stop-skill"]')).toBeNull();
    expect(app.querySelector('form[data-act="stop-skill-reason"]')).toBeNull();

    const resumeBtn = app.querySelector<HTMLButtonElement>('button[data-act="resume-skill"]')!;
    expect(resumeBtn.textContent).toBe("Resume");
    expect(resumeBtn.getAttribute("aria-label")).toBe("Resume chart-check");
    resumeBtn.click();

    await vi.waitFor(() => expect(app.querySelector('button[data-act="stop-skill"]')).not.toBeNull());
    expect(app.querySelector(".skill-row .state-pill")?.textContent).toBe("Offered");
    expect(app.querySelector<HTMLButtonElement>('button[data-act="stop-skill"]')!.disabled).toBe(false);
  });

  it("restores focus on Cancel and Escape, disables stop form controls while in flight, and restores them on error", async () => {
    let answerStop!: (r: Response) => void;
    const get = vi.fn(async (url: string, init?: RequestInit) => {
      if (init?.method === "POST") return new Promise<Response>((r) => { answerStop = r; });
      if (url.startsWith("/api/skills/recommendations?")) return jsonResp({ enabled: false });
      if (url.startsWith("/api/skills?")) return jsonResp({ enabled: true, repository: "Smana/maku", viewer: { canStop: true, canResume: true }, skills: [skill()] });
      if (url === "/api/handoffs/repositories") return jsonResp({ repositories: ["Smana/maku"] });
      return jsonResp({}, 404);
    });
    const app = document.createElement("div");
    document.body.append(app);
    try {
      await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills");
      const stopBtn = app.querySelector<HTMLButtonElement>('button[data-act="stop-skill"]')!;
      stopBtn.click();
      app.querySelector<HTMLButtonElement>('button[data-act="cancel-stop-skill"]')!.click();
      expect(document.activeElement).toBe(stopBtn);

      stopBtn.click();
      const form = app.querySelector<HTMLFormElement>('form[data-act="stop-skill-reason"]')!;
      const reason = form.querySelector<HTMLTextAreaElement>("textarea")!;
      reason.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true }));
      expect(app.querySelector('form[data-act="stop-skill-reason"]')).toBeNull();
      expect(document.activeElement).toBe(stopBtn);

      stopBtn.click();
      const form2 = app.querySelector<HTMLFormElement>('form[data-act="stop-skill-reason"]')!;
      const reason2 = form2.querySelector<HTMLTextAreaElement>("textarea")!;
      const go = form2.querySelector<HTMLButtonElement>('button[type="submit"]')!;
      const cancel = form2.querySelector<HTMLButtonElement>('button[data-act="cancel-stop-skill"]')!;
      reason2.value = "Bad step";
      form2.dispatchEvent(new Event("submit", { cancelable: true }));

      expect(reason2.disabled).toBe(true);
      expect(cancel.disabled).toBe(true);
      expect(go.disabled).toBe(true);
      expect(go.textContent).toBe("Stopping…");
      expect(go.getAttribute("aria-busy")).toBe("true");
      // Escape while submitting does not dismiss the form.
      reason2.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true }));
      expect(app.querySelector('form[data-act="stop-skill-reason"]')).toBe(form2);

      answerStop(jsonResp({ code: "boom", message: "Stop failed." }, 500));
      await vi.waitFor(() => expect(go.disabled).toBe(false));
      expect(reason2.disabled).toBe(false);
      expect(cancel.disabled).toBe(false);
      expect(go.textContent).toBe("Stop now");
      expect(go.hasAttribute("aria-busy")).toBe(false);
      expect(app.querySelector(".lessons-notice")?.textContent).toBe("Stop failed.");
    } finally {
      app.remove();
    }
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
    expect(intro?.textContent).toBe("Skills are written in the repository's .agents/skills/ folder. Runs read them. Maku does not edit skills: write them there. Maku recommends where a skill would help; drafting one files an issue a run turns into a pull request.");
    expect(intro?.querySelector("code")?.textContent).toBe(".agents/skills/");
  });

  const SKILL_MD = [
    "---", "name: module-interface", "description: Shape a Go package's exported surface.", "metadata:", "  maku-roles: \"implementer tester\"", "---", "",
    "# Module interface", "", "Keep the surface small.", "", "## Steps", "", "1. Read the package comment.", "2. Run `task check`.", "",
    "```go", "func New() *T", "```", "", "<script>alert(1)</script><img src=x onerror=alert(1)> stays text.",
  ].join("\n");

  function detailFetcher(over: Record<string, unknown> = {}, text = SKILL_MD, history: unknown[] = []) {
    return vi.fn(async (url: string) => {
      if (url.startsWith("/api/skills/smana/maku/module-interface")) {
        return jsonResp({ enabled: true, repository: "Smana/maku", commit: "0123456789abcdef", viewer: { canStop: true, canResume: true },
          skill: skill({ name: "module-interface", roles: ["implementer", "tester"], ...over }), text,
          runs: [{ runID: "aaaaaaaa", roomID: "4qfrg7kc", role: "implementer", commit: "0123456", at: "2026-12-20T10:00:00Z" }],
          history, links: { file: "https://github.com/Smana/maku/blob/0123456/.agents/skills/module-interface/SKILL.md", history: "https://github.com/Smana/maku/commits/HEAD/.agents/skills/module-interface" } });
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

  it("shows the outcome line on the skill's side card", async () => {
    const app = await openDetail(detailFetcher({ outcome: "30 days: not enough runs yet (1)" }));
    expect(app.querySelector(".skill-summary .skill-outcome")?.textContent).toBe("30 days: not enough runs yet (1)");
  });

  it("offers Resume, not Stop, on a stopped skill's page", async () => {
    const app = await openDetail(detailFetcher({ state: "stopped", stoppedBy: "bob" }));
    expect(app.querySelector('button[data-act="resume-skill"]')).not.toBeNull();
    expect(app.querySelector('button[data-act="stop-skill"]')).toBeNull();
  });

  it("explains why SKILL.md was not served when a refused skill is still on the default branch", async () => {
    const app = await openDetail(detailFetcher({ state: "refused", refusal: "secret_found", onDefaultBranch: true }, ""));
    const msg = app.querySelector("article.skill-doc .skill-state")?.textContent ?? "";
    expect(msg).toBe("its SKILL.md or description looks like it holds a secret");
    expect(msg).not.toContain("not on the default branch");

    const fallback = await openDetail(detailFetcher({ state: "refused", refusal: "unknown_code", onDefaultBranch: true }, ""));
    expect(fallback.querySelector("article.skill-doc .skill-state")?.textContent).toBe("This skill was refused and its SKILL.md was not served.");

    const gone = await openDetail(detailFetcher({ state: "stopped", onDefaultBranch: false }, ""));
    expect(gone.querySelector("article.skill-doc .skill-state")?.textContent).toBe("SKILL.md is not on the default branch any more.");
  });

  it("renders stop and resume history entries with capitalised past-tense verbs", async () => {
    const app = await openDetail(detailFetcher({}, SKILL_MD, [
      { action: "stop", actor: "bob", reason: "wrong target", at: "2026-12-21T09:00:00Z" },
      { action: "resume", actor: "alice", reason: "", at: "2026-12-22T09:00:00Z" },
    ]));
    const items = [...app.querySelectorAll(".skill-history li")].map((li) => li.textContent);
    expect(items[0]).toMatch(/^Stopped by @bob on .*: wrong target$/);
    expect(items[1]).toMatch(/^Resumed by @alice on /);
  });
});

describe("Skills tab with recommendations down", () => {
  it("still renders the list when the recommendations request fails on the network", async () => {
    const get = vi.fn(async (url: string) => {
      if (url.startsWith("/api/skills/recommendations?")) throw new TypeError("network down");
      if (url.startsWith("/api/skills?")) return jsonResp({ enabled: true, repository: "Smana/maku", viewer: { canStop: false, canResume: false }, skills: [skill()] });
      return jsonResp({}, 404);
    });
    const app = document.createElement("div");
    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills");
    expect(app.querySelectorAll(".skill-row")).toHaveLength(1);
    expect(app.querySelector(".skills-recommended")?.textContent).toContain("could not be read right now");
  });
});

describe("Skills tab loading", () => {
  it("draws the list before the recommendations answer, then fills their section", async () => {
    let answer: (r: Response) => void = () => {};
    const recsAnswer = new Promise<Response>((r) => { answer = r; });
    const get = vi.fn(async (url: string) => {
      if (url.startsWith("/api/skills/recommendations?")) return recsAnswer;
      if (url.startsWith("/api/skills?")) return jsonResp({ enabled: true, repository: "Smana/maku", viewer: { canStop: false, canResume: false }, skills: [skill()] });
      return jsonResp({}, 404);
    });
    const host = document.createElement("div");
    const done = renderSkillsTab(host, "Smana/maku", get as unknown as typeof fetch, () => {});
    await vi.waitFor(() => expect(host.querySelectorAll(".skill-row")).toHaveLength(1));
    expect(host.querySelector(".rec-slot")).not.toBeNull();
    answer(jsonResp({ enabled: true, viewer: { maintainer: false }, findMore: { configured: false },
      cards: [{ key: "ci_check:lint", rule: "ci_check", suggestion: "A skill for lint", model: false, removal: false, evidence: [], ids: ["x"], prompt: "p" }] }));
    await expect(done).resolves.toBe(true);
    expect(host.querySelector(".rec-slot")).toBeNull();
    expect(host.textContent).toContain("A skill for lint");
  });

  it("lets no older load draw over a newer one on the same host", async () => {
    let first: (r: Response) => void = () => {};
    let calls = 0;
    const list = (name: string) => jsonResp({ enabled: true, repository: "Smana/maku", viewer: { canStop: false, canResume: false }, skills: [skill({ name })] });
    const get = vi.fn(async (url: string) => {
      if (url.startsWith("/api/skills/recommendations?")) return jsonResp({ enabled: false });
      if (url.startsWith("/api/skills?")) {
        calls++;
        return calls === 1 ? new Promise<Response>((r) => { first = r; }) : list("newer");
      }
      return jsonResp({}, 404);
    });
    const host = document.createElement("div");
    const older = renderSkillsTab(host, "Smana/maku", get as unknown as typeof fetch, () => {});
    await renderSkillsTab(host, "Smana/maku", get as unknown as typeof fetch, () => {});
    first(list("older"));
    await expect(older).resolves.toBe(false);
    expect(host.querySelector(".skill-row h3")?.textContent).toBe("newer");
  });
});
