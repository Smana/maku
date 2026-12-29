// SPDX-License-Identifier: Apache-2.0

// The Skills tab beside the policies: each has its own switch and its own read.

import { afterEach, describe, expect, it } from "vitest";
import { mountIndex } from "../src/policies-index";
import { repositoryPage, tabOf } from "../src/repository-page";
import { learningHref } from "../src/settings";

const answer = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });

async function open(capabilities: Record<string, boolean>, search = ""): Promise<{ app: HTMLElement; asked: string[] }> {
  history.replaceState(null, "", `/policies/acme/web${search}`);
  const asked: string[] = [];
  const app = document.createElement("div");
  await repositoryPage(app, "acme/web", (async (url: string) => {
    asked.push(url);
    if (url === "/api/install") return answer({ unsafe: [], capabilities });
    if (url.startsWith("/api/skills?")) return answer({ enabled: true, repository: "acme/web", skills: [] });
    return answer({ message: "The factory did not answer." }, 503);
  }) as unknown as typeof fetch);
  await new Promise((r) => setTimeout(r));
  return { app, asked };
}

const tabs = (app: HTMLElement) => [...app.querySelectorAll(".page-tabs a")].map((a) => a.textContent);
const shown = (app: HTMLElement) => [...app.querySelectorAll<HTMLElement>("section[class^=repository-]")].filter((p) => !p.hidden).map((p) => p.className);

afterEach(() => history.replaceState(null, "", "/"));

describe("a repository's Skills tab", () => {
  it("is the whole page when policies are off, and asks nothing of them", async () => {
    const { app, asked } = await open({ policies: false, skills: true });
    expect(tabs(app)).toEqual(["Skills", "Suggestions"]);
    expect(shown(app)).toEqual(["repository-skills"]);
    expect(app.querySelector(".breadcrumb a")?.textContent).toBe("Repositories");
    expect(app.textContent).toContain("No run skills yet");
    expect(asked.some((u) => u.startsWith("/api/policy/"))).toBe(false);
  });

  it("still works when the policies cannot be read", async () => {
    const { app } = await open({ policies: true, skills: true }, "?tab=skills");
    expect(tabs(app)).toEqual(["Policies", "Decisions", "Edit", "Skills", "Suggestions"]);
    expect(app.querySelector(".repository-skills")?.textContent).toContain("No run skills yet");
    expect(app.querySelector(".repository-policies button")?.textContent).toContain("Retry");
  });

  it("is absent when skills are off", async () => {
    const { app } = await open({ policies: true, skills: false });
    expect(tabs(app)).not.toContain("Skills");
  });

  it("reads its skills only when it opens", async () => {
    const { asked } = await open({ policies: true, skills: true });
    expect(asked.some((u) => u.startsWith("/api/skills"))).toBe(false);
  });

  it("has an address", () => expect(tabOf("?tab=skills", "")).toBe("skills"));
});

describe("the Repositories index with policies off and skills on", () => {
  it("lists served repositories linking straight to ?tab=skills without calling /api/policy/", async () => {
    const asked: string[] = [];
    const app = document.createElement("div");
    await mountIndex(app, (async (url: string) => {
      asked.push(url);
      if (url === "/api/install") return answer({ unsafe: [], capabilities: { policies: false, skills: true } });
      if (url === "/api/handoffs/repositories") return answer({ repositories: ["Acme/web"] });
      return answer({}, 404);
    }) as unknown as typeof fetch);
    expect(asked.some((u) => u.startsWith("/api/policy/"))).toBe(false);
    const a = app.querySelector<HTMLAnchorElement>("a[href='/policies/acme/web?tab=skills']");
    expect(a?.textContent).toBe("Acme/web");
  });
});

describe("the old Learning page's addresses", () => {
  it.each([
    ["?repo=Acme/web&tab=skills", "/policies/acme/web?tab=skills"],
    ["?repo=acme/web&tab=skills&skill=chart-check", "/policies/acme/web?tab=skills&skill=chart-check"],
    ["?repo=acme/web", "/policies/acme/web?tab=skills"],
    ["", "/policies"],
    ["?repo=//evil.example", "/policies"],
  ])("%s leads to %s", (search, href) => expect(learningHref(search)).toBe(href));
});
