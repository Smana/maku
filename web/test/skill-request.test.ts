// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it, vi } from "vitest";
import { fileSkillRequest, skillIssueURL, SkillRequestOnGitHub, skillRequestForm, skillRequestIssue } from "../src/skill-request";

function jsonResp(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

describe("skillRequestIssue", () => {
  it("puts the request on the first lines the factory reads", () => {
    const issue = skillRequestIssue({ sentence: "  How to change\na chart  ", lessons: [3, 7, 3] });
    expect(issue.body.split("\n").slice(0, 2)).toEqual(["skill: generate How to change a chart", "lessons: L-3 L-7"]);
    expect(issue.title).toBe("skills: How to change a chart");
  });

  it("omits the lessons line without lessons and caps the title", () => {
    const issue = skillRequestIssue({ sentence: "x".repeat(80) });
    expect(issue.body.split("\n")[1]).toBe("");
    expect(issue.title.startsWith("skills: x")).toBe(true);
    expect(issue.title.length).toBeLessThanOrEqual("skills: ".length + 60);
  });

  it("holds the draft template: Goal, Requirements, Scope and Acceptance check, in order", () => {
    const { body } = skillRequestIssue({ sentence: "Release notes", lessons: [3, 7] });
    const headings = body.split("\n").filter((l) => l.startsWith("## "));
    expect(headings).toEqual(["## Goal", "## Requirements", "## Scope", "## Acceptance check"]);
    // The hand-off floor asks a scope question unless Scope names a path (internal/intake/floor.go).
    expect(body.slice(body.indexOf("## Scope"), body.indexOf("## Acceptance check"))).toContain("`.agents/skills/<name>/`");
    const goal = body.slice(body.indexOf("## Goal"), body.indexOf("## Requirements"));
    expect(goal).toContain("Release notes");
    const req = body.slice(body.indexOf("## Requirements"), body.indexOf("## Scope"));
    expect(req).toContain(".agents/skills/<name>/");
    expect(req).toContain("maku-roles");
    for (const s of ["Request", "Lessons used", "Already documented", "Should load / should not load"]) expect(req).toContain(s);
    expect(req).toContain("L-3, L-7");
    const acc = body.slice(body.indexOf("## Acceptance check"));
    expect(acc).toContain("frontmatter parses");
    expect(acc).toContain("Nothing outside `.agents/skills/` changes");
  });

  it("names no lessons in the requirements when none are codified", () => {
    const { body } = skillRequestIssue({ sentence: "Release notes" });
    expect(body).not.toMatch(/L-\d/);
  });
});

describe("skillRequestIssue hardening", () => {
  for (const sentence of ["## Requirements", "``` x"]) {
    it(`keeps "${sentence}" from forming a heading or fence`, () => {
      const { body } = skillRequestIssue({ sentence });
      expect(body.split("\n").filter((l) => l.startsWith("## "))).toEqual(["## Goal", "## Requirements", "## Scope", "## Acceptance check"]);
      expect(body.split("\n").filter((l) => l.startsWith("```"))).toEqual([]);
    });
  }

  it("cuts the title by code points", () => {
    const { title } = skillRequestIssue({ sentence: "😀".repeat(80) });
    expect(Array.from(title).length).toBe("skills: ".length + 60);
    expect(title).not.toMatch(/[\ud800-\udbff](?![\udc00-\udfff])/);
  });
});

describe("skillIssueURL", () => {
  it("stays under GitHub's URL limit for the longest sentence", () => {
    const issue = skillRequestIssue({ sentence: "😀".repeat(256), lessons: [1, 2, 3, 4, 5, 6, 7, 8] });
    const url = skillIssueURL("Smana/maku", issue);
    expect(url.length).toBeLessThanOrEqual(7500);
    expect(new URL(url).searchParams.get("body")?.startsWith("skill: generate ")).toBe(true);
  });

  it("builds GitHub's new-issue page with the trigger label", () => {
    const url = skillIssueURL("Smana/maku", { title: "skills: x", body: "skill: generate x" });
    expect(url.startsWith("https://github.com/Smana/maku/issues/new?")).toBe(true);
    const q = new URL(url).searchParams;
    expect(q.get("title")).toBe("skills: x");
    expect(q.get("body")).toBe("skill: generate x");
    expect(q.get("labels")).toBe("factory/ready");
  });
});

describe("fileSkillRequest", () => {
  it("files a drafted issue through the hand-off, never the planner", async () => {
    const calls: { url: string; body: any }[] = [];
    const get = vi.fn(async (url: string, init?: RequestInit) => {
      calls.push({ url, body: init?.body ? JSON.parse(String(init.body)) : undefined });
      if (url === "/api/handoffs") return jsonResp({ id: "h1", ready: true });
      if (url === "/api/handoffs/h1/check") return jsonResp({ id: "h1", hash: "abc", canStart: true });
      if (url === "/api/handoffs/h1/start") return jsonResp({ repository: "Smana/maku", issue: 12, url: "https://github.com/Smana/maku/issues/12" });
      return jsonResp({}, 404);
    });
    const filed = await fileSkillRequest("Smana/maku", { sentence: "Release notes", lessons: [3] }, get as unknown as typeof fetch);
    expect(filed).toEqual({ issue: 12, url: "https://github.com/Smana/maku/issues/12" });
    expect(calls.map((c) => c.url)).toEqual(["/api/handoffs", "/api/handoffs/h1/check", "/api/handoffs/h1/start"]);
    expect(calls[0].body.repository).toBe("Smana/maku");
    expect(calls[0].body.text).toBeUndefined();
    expect(calls[0].body.issues[0].title).toBe("skills: Release notes");
    expect(calls[0].body.issues[0].body.startsWith("skill: generate Release notes\nlessons: L-3")).toBe(true);
    expect(calls[2].body).toEqual({ hash: "abc" });
  });

  it("stops when the viewer cannot start a task", async () => {
    const get = vi.fn(async (url: string) =>
      url === "/api/handoffs" ? jsonResp({ id: "h1", ready: true }) : jsonResp({ id: "h1", hash: "abc", canStart: false, canStartWhy: "not_maintainer" }),
    );
    const err = await fileSkillRequest("Smana/maku", { sentence: "x" }, get as unknown as typeof fetch).catch((e) => e);
    expect(err).toBeInstanceOf(Error);
    expect(err).not.toBeInstanceOf(SkillRequestOnGitHub);
    expect(get).toHaveBeenCalledTimes(2);
  });

  for (const why of ["not_linked", "access_unwired"]) {
    it(`offers GitHub's pre-filled issue when the check answers ${why}`, async () => {
      const get = vi.fn(async (url: string) =>
        url === "/api/handoffs" ? jsonResp({ id: "h1", ready: true }) : jsonResp({ id: "h1", hash: "abc", canStart: false, canStartWhy: why }),
      );
      const err = await fileSkillRequest("Smana/maku", { sentence: "Release notes" }, get as unknown as typeof fetch).catch((e) => e);
      expect(err).toBeInstanceOf(SkillRequestOnGitHub);
      const q = new URL((err as SkillRequestOnGitHub).url).searchParams;
      expect(q.get("title")).toBe("skills: Release notes");
      expect(q.get("body")?.startsWith("skill: generate Release notes\n")).toBe(true);
      expect(q.get("labels")).toBe("factory/ready");
      expect(get).toHaveBeenCalledTimes(2);
    });
  }
});

// The real shapes, pinned by internal/humanapi TestTheSkillRequestRefusalsTheWebFallsBackOn: under
// local sign-in the draft hand-off refuses at create (and again at check) before any canStartWhy.
const refusals: [string, number, Record<string, string>][] = [
  ["create", 403, { error: "not_linked", message: "Link your GitHub account to start a task." }],
  ["create", 503, { error: "repository_unverified", message: "Access to the repository could not be verified." }],
  ["check", 403, { error: "not_linked", message: "Link your GitHub account to start a task." }],
];

describe("fileSkillRequest under local sign-in", () => {
  for (const [route, status, body] of refusals) {
    it(`offers GitHub's pre-filled issue when ${route} answers ${status} ${body.error}`, async () => {
      const get = vi.fn(async (url: string) => {
        if (url === "/api/handoffs") return route === "create" ? jsonResp(body, status) : jsonResp({ id: "h1", ready: true });
        return jsonResp(body, status);
      });
      const err = await fileSkillRequest("Smana/maku", { sentence: "Release notes", lessons: [3] }, get as unknown as typeof fetch).catch((e) => e);
      expect(err).toBeInstanceOf(SkillRequestOnGitHub);
      const q = new URL((err as SkillRequestOnGitHub).url).searchParams;
      expect(q.get("body")?.startsWith("skill: generate Release notes\nlessons: L-3\n")).toBe(true);
      expect(q.get("labels")).toBe("factory/ready");
      expect(get).toHaveBeenCalledTimes(route === "create" ? 1 : 2);
    });
  }

  it("keeps any other refusal an error with its message", async () => {
    const get = vi.fn(async () => jsonResp({ error: "unresolved_marker", message: "The plan has an open question." }, 400));
    const err = await fileSkillRequest("Smana/maku", { sentence: "x" }, get as unknown as typeof fetch).catch((e) => e);
    expect(err).toBeInstanceOf(Error);
    expect(err).not.toBeInstanceOf(SkillRequestOnGitHub);
    expect((err as Error).message).toBe("The plan has an open question.");
  });

  it("shows the GitHub link in the form when create answers 403 not_linked", async () => {
    const get = vi.fn(async () => jsonResp({ error: "not_linked" }, 403));
    const form = skillRequestForm("Smana/maku", get as unknown as typeof fetch, [3, 7]);
    form.querySelector("textarea")!.value = "Release notes";
    form.dispatchEvent(new Event("submit", { cancelable: true }));
    await vi.waitFor(() => expect(form.querySelector('a[data-act="skill-request-github"]')).not.toBeNull());
    expect(form.querySelector(".skill-request-status")?.textContent).not.toContain("Could not file");
  });
});

describe("skillRequestForm", () => {
  it("names the lessons it codifies and refuses an empty sentence", async () => {
    const get = vi.fn(async () => jsonResp({}, 500));
    const form = skillRequestForm("Smana/maku", get as unknown as typeof fetch, [3, 7]);
    expect(form.textContent).toContain("L-3, L-7");
    form.dispatchEvent(new Event("submit", { cancelable: true }));
    expect(get).not.toHaveBeenCalled();
    expect(form.querySelector(".skill-request-status")?.textContent).toContain("one sentence");
  });

  it("refuses a sentence over the factory's byte limit", () => {
    const get = vi.fn(async () => jsonResp({}, 500));
    const form = skillRequestForm("Smana/maku", get as unknown as typeof fetch);
    form.querySelector("textarea")!.value = "é".repeat(600);
    form.dispatchEvent(new Event("submit", { cancelable: true }));
    expect(get).not.toHaveBeenCalled();
    expect(form.querySelector(".skill-request-status")?.textContent).toContain("1024 bytes");
  });

  it("stays disabled after filing, so a second click files nothing", async () => {
    const get = vi.fn(async (url: string) => {
      if (url === "/api/handoffs") return jsonResp({ id: "h1", ready: true });
      if (url === "/api/handoffs/h1/check") return jsonResp({ id: "h1", hash: "abc", canStart: true });
      return jsonResp({ issue: 12, url: "https://github.com/Smana/maku/issues/12" });
    });
    const form = skillRequestForm("Smana/maku", get as unknown as typeof fetch);
    form.querySelector("textarea")!.value = "Release notes";
    form.dispatchEvent(new Event("submit", { cancelable: true }));
    await vi.waitFor(() => expect(form.querySelector(".skill-request-status a")).not.toBeNull());
    await vi.waitFor(() => expect(get).toHaveBeenCalledTimes(3));
    const submit = form.querySelector<HTMLButtonElement>('button[type="submit"]')!;
    await vi.waitFor(() => expect(submit.disabled).toBe(true));
    form.dispatchEvent(new Event("submit", { cancelable: true }));
    expect(get).toHaveBeenCalledTimes(3);
  });

  it("links the filed issue", async () => {
    const get = vi.fn(async (url: string) => {
      if (url === "/api/handoffs") return jsonResp({ id: "h1", ready: true });
      if (url === "/api/handoffs/h1/check") return jsonResp({ id: "h1", hash: "abc", canStart: true });
      return jsonResp({ issue: 12, url: "https://github.com/Smana/maku/issues/12" });
    });
    const done = vi.fn();
    const form = skillRequestForm("Smana/maku", get as unknown as typeof fetch, [], done);
    form.querySelector("textarea")!.value = "Release notes";
    form.dispatchEvent(new Event("submit", { cancelable: true }));
    await vi.waitFor(() => expect(form.querySelector(".skill-request-status a")).not.toBeNull());
    expect(form.querySelector(".skill-request-status a")?.getAttribute("href")).toBe("https://github.com/Smana/maku/issues/12");
    expect(done).toHaveBeenCalledWith("Filed #12.");
  });

  it("offers GitHub's pre-filled issue under local sign-in", async () => {
    const get = vi.fn(async (url: string) =>
      url === "/api/handoffs" ? jsonResp({ id: "h1", ready: true }) : jsonResp({ id: "h1", hash: "abc", canStart: false, canStartWhy: "not_linked" }),
    );
    const form = skillRequestForm("Smana/maku", get as unknown as typeof fetch);
    form.querySelector("textarea")!.value = "Release notes";
    form.dispatchEvent(new Event("submit", { cancelable: true }));
    await vi.waitFor(() => expect(form.querySelector('a[data-act="skill-request-github"]')).not.toBeNull());
    const link = form.querySelector<HTMLAnchorElement>('a[data-act="skill-request-github"]')!;
    expect(link.href.startsWith("https://github.com/Smana/maku/issues/new?")).toBe(true);
    expect(link.rel).toContain("noopener");
  });
});
