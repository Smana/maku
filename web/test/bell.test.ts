// SPDX-License-Identifier: Apache-2.0
// @vitest-environment jsdom
import { expect, test } from "vitest";
import { mountBell } from "../src/bell";
import { mountSettings } from "../src/settings";

const settle = () => new Promise((r) => setTimeout(r));
const tip = (over: object) => ({ repository: "acme/web", entry: "scope", pain: "off_course", line: "Say what to leave alone.", source: "https://maku.build/docs/", state: "open", kept: false, new: false, at: "2027-04-02T10:00:00Z", ...over });
async function bell(tips: object[], on = true) {
  const sent: { url: string; body?: unknown }[] = [];
  const get = (async (url: string, init?: RequestInit) => {
    if (init?.method === "PUT" || init?.method === "POST") {
      sent.push({ url: String(url), body: init.body ? JSON.parse(String(init.body)) : undefined });
      return new Response(null, { status: 204 });
    }
    const body = String(url).includes("/api/install") ? { unsafe: [], version: "t", capabilities: { recommendations: on } } : { tips, ask: true, start: true };
    return new Response(JSON.stringify(body), { status: 200 });
  }) as typeof fetch;
  const host = document.createElement("div");
  document.body.replaceChildren(host);
  mountBell(host, get);
  await settle(); await settle();
  return { host, sent, btn: host.querySelector<HTMLButtonElement>("[data-act=bell]") };
}

test("an install that is off shows no bell", async () => {
  expect((await bell([], false)).btn).toBeNull();
});

test("no tips hides the bell", async () => {
  expect((await bell([])).btn).toBeNull();
});

test("opening the bell clears the unread dot via POST /api/advice/seen", async () => {
  const { btn, sent } = await bell([tip({ new: true }), tip({ entry: "split", new: true })]);
  expect(btn!.hasAttribute("data-new")).toBe(true);
  expect(btn!.getAttribute("aria-label")).toBe("Recommendations, something new");
  expect(btn!.textContent).toBe("Recommendations"); // no number; only the phone menu shows the name
  btn!.click();
  await settle();
  expect(sent[0].url).toBe("/api/advice/seen");
  expect(btn!.hasAttribute("data-new")).toBe(false);
  expect(btn!.getAttribute("aria-label")).toBe("Recommendations");
});

test("open and past tips, by repository", async () => {
  const { host, btn } = await bell([tip({ room: "k3f7a2qz" }), tip({ entry: "split", line: "Hand over one part.", state: "used" }), tip({ repository: "acme/api", entry: "why", line: "Ask for the why." })]);
  btn!.click();
  expect([...host.querySelectorAll("h2")].map((h) => h.textContent)).toEqual(["Open", "History"]);
  expect([...host.querySelectorAll("h3")].map((h) => h.textContent)).toEqual(["acme/web", "acme/api", "acme/web"]);
  expect(host.querySelector<HTMLAnchorElement>("a[href='/r/k3f7a2qz']")).not.toBeNull();
});

test("a switch is saved with the other one's value", async () => {
  const { host, btn, sent } = await bell([tip({})]);
  btn!.click();
  host.querySelector<HTMLInputElement>("input[name=ask]")!.click();
  await settle();
  expect(sent.at(-1)).toEqual({ url: "/api/advice/switches", body: { ask: false, start: true } });
});

test("/system shows recommendation switches when enabled and omits them when disabled", async () => {
  const makeGet = (on: boolean) => (async (url: string) => {
    if (String(url).includes("/api/install")) {
      return new Response(JSON.stringify({ unsafe: [], version: "t", capabilities: { recommendations: on } }), { status: 200 });
    }
    if (String(url).includes("/api/advice")) {
      return new Response(JSON.stringify({ tips: [], ask: true, start: false }), { status: 200 });
    }
    return new Response(JSON.stringify({}), { status: 200 });
  }) as typeof fetch;

  const onApp = document.createElement("div");
  document.body.replaceChildren(onApp);
  await mountSettings(onApp, "/system", makeGet(true));
  expect(onApp.querySelector(".settings-recommendations")?.textContent).toContain("After a task, ask what went wrong or suggest a tip");
  expect(onApp.querySelector<HTMLInputElement>("input[name=start]")?.checked).toBe(false);

  const offApp = document.createElement("div");
  document.body.replaceChildren(offApp);
  await mountSettings(offApp, "/system", makeGet(false));
  expect(offApp.querySelector(".settings-recommendations")).toBeNull();
});

test("a failed act says so, and the tip stays", async () => {
  const get = (async (url: string, init?: RequestInit) => {
    if (init?.method === "POST") return new Response("no", { status: 503 });
    return new Response(JSON.stringify(String(url).includes("/api/install") ? { unsafe: [], version: "t", capabilities: { recommendations: true } } : { tips: [tip({})], ask: true, start: true }), { status: 200 });
  }) as typeof fetch;
  const host = document.createElement("div");
  document.body.replaceChildren(host);
  mountBell(host, get);
  await settle(); await settle();
  host.querySelector<HTMLButtonElement>("[data-act=bell-dismiss]")!.click();
  await settle(); await settle();
  expect(host.querySelector("[role=status]")!.textContent).toBe("That was not saved. Try again.");
  expect(host.querySelector("[data-act=bell-dismiss]")).not.toBeNull();
});

test("the first tip of a page brings the bell without a reload", async () => {
  const tips: object[] = [];
  const { host } = await bell(tips);
  expect(host.querySelector("[data-act=bell]")).toBeNull();
  tips.push(tip({ new: true }));
  document.dispatchEvent(new Event("maku:tips"));
  await settle(); await settle();
  expect(host.querySelector("[data-act=bell]")).not.toBeNull();
});

interface FullBellOpts {
  tips?: object[];
  fixes?: object[] | "404" | "network";
  readiness?: object[] | "404" | "network";
  skills?: { repositories?: object[]; publicSkills?: object } | "404" | "network";
  onPost?: (url: string, body: unknown) => Response;
}

async function fullBell(opts: FullBellOpts = {}) {
  const sent: { url: string; method: string; body?: unknown }[] = [];
  const get = (async (url: string, init?: RequestInit) => {
    const path = String(url);
    const method = init?.method ?? "GET";
    if (method === "POST" || method === "PUT") {
      const body = init?.body ? JSON.parse(String(init.body)) : undefined;
      sent.push({ url: path, method, body });
      if (opts.onPost) return opts.onPost(path, body);
      return new Response(null, { status: 204 });
    }
    if (path.includes("/api/install")) {
      return new Response(JSON.stringify({ unsafe: [], version: "t", capabilities: { recommendations: true } }), { status: 200 });
    }
    if (path.includes("/api/advice/fixes")) {
      if (opts.fixes === "network") throw new TypeError("Failed to fetch");
      if (opts.fixes === "404") return new Response("not found", { status: 404 });
      return new Response(JSON.stringify({ fixes: opts.fixes ?? [] }), { status: 200 });
    }
    if (path.includes("/api/advice/readiness")) {
      if (opts.readiness === "network") throw new TypeError("Failed to fetch");
      if (opts.readiness === "404") return new Response("not found", { status: 404 });
      return new Response(JSON.stringify({ items: opts.readiness ?? [] }), { status: 200 });
    }
    if (path.includes("/api/advice/skills")) {
      if (opts.skills === "network") throw new TypeError("Failed to fetch");
      if (opts.skills === "404") return new Response("not found", { status: 404 });
      return new Response(JSON.stringify({ repositories: opts.skills?.repositories ?? [], ...(opts.skills?.publicSkills ? { publicSkills: opts.skills.publicSkills } : {}) }), { status: 200 });
    }
    return new Response(JSON.stringify({ tips: opts.tips ?? [], ask: true, start: true }), { status: 200 });
  }) as typeof fetch;
  const host = document.createElement("div");
  document.body.replaceChildren(host);
  mountBell(host, get);
  await settle(); await settle();
  return { host, sent, btn: host.querySelector<HTMLButtonElement>("[data-act=bell]") };
}

test("Stage 2/3 endpoints returning 404 or network errors never break Stage 1 bell", async () => {
  const { host, btn, sent } = await fullBell({
    tips: [tip({ new: true })],
    fixes: "404",
    readiness: "network",
    skills: "404",
  });
  expect(btn).not.toBeNull();
  expect(btn!.hasAttribute("data-new")).toBe(true);
  btn!.click();
  await settle();
  expect(sent[0].url).toBe("/api/advice/seen");
  expect([...host.querySelectorAll("h2")].map((h) => h.textContent)).toEqual(["Open"]);
  expect(host.querySelector("input[name=ask]")).not.toBeNull();
});

test("R11: open fix shows the bell with 0 tips, sends to maintainers, and renders the opened PR link", async () => {
  const { host, btn, sent } = await fullBell({
    fixes: [{
      repository: "acme/web", fixId: "rule-scope", pain: "off_course", kind: "rule",
      title: "Add scope rule to AGENTS.md", summary: "Remind agents to stay within the named paths.",
      source: "https://maku.build/docs/use/recommendations/", state: "open", taskCount: 3,
    }],
    onPost: (url, body) => {
      if (url === "/api/advice/fixes" && (body as { act?: string }).act === "send") {
        return new Response(JSON.stringify({ url: "https://github.com/acme/web/pull/42", kind: "rule" }), { status: 201 });
      }
      return new Response(null, { status: 204 });
    },
  });
  expect(btn).not.toBeNull();
  expect(btn!.hasAttribute("data-new")).toBe(true);
  btn!.click();
  expect(host.querySelector("h2")!.textContent).toBe("Repository fixes");
  expect(host.textContent).toContain("Add scope rule to AGENTS.md");
  expect(host.textContent).toContain("Remind agents to stay within the named paths.");
  expect(host.textContent).toContain("Based on 3 tasks in 30 days. Filed anonymously — nobody is named.");

  host.querySelector<HTMLButtonElement>("[data-act=bell-fix-send]")!.click();
  await settle(); await settle();

  expect(sent).toEqual([{ url: "/api/advice/fixes", method: "POST", body: { repository: "acme/web", fixId: "rule-scope", act: "send" } }]);
  const prLink = host.querySelector<HTMLAnchorElement>("a[href='https://github.com/acme/web/pull/42']");
  expect(prLink).not.toBeNull();
  expect(prLink!.textContent).toBe("Open PR ↗");
  expect(btn!.hasAttribute("data-new")).toBe(false);
});

test("R11: dismissing a fix posts act=dismiss and removes it; a failed press shows an inline error", async () => {
  let failOnce = true;
  const { host, btn, sent } = await fullBell({
    fixes: [{
      repository: "acme/api", fixId: "issue-checks", pain: "not_done", kind: "issue",
      title: "Add acceptance check template", summary: "Ask for a test command in new issues.",
      source: "https://maku.build/docs/use/recommendations/", state: "open", taskCount: 4,
    }],
    onPost: () => {
      if (failOnce) { failOnce = false; return new Response("unavailable", { status: 503 }); }
      return new Response(null, { status: 204 });
    },
  });
  btn!.click();
  host.querySelector<HTMLButtonElement>("[data-act=bell-fix-dismiss]")!.click();
  await settle(); await settle();
  expect(host.querySelector(".bell-error")?.textContent).toBe("That was not saved. Try again.");
  expect(host.querySelector("[role=status]")!.textContent).toBe("That was not saved. Try again.");
  expect(host.querySelector("[data-act=bell-fix-dismiss]")).not.toBeNull();

  host.querySelector<HTMLButtonElement>("[data-act=bell-fix-dismiss]")!.click();
  await settle(); await settle();
  expect(sent.at(-1)).toEqual({ url: "/api/advice/fixes", method: "POST", body: { repository: "acme/api", fixId: "issue-checks", act: "dismiss" } });
  expect(host.querySelector("[data-act=bell-fix-dismiss]")).toBeNull();
  expect(btn!.hasAttribute("data-new")).toBe(false);
});

test("R11 & R12: sent fix links its issue, merged fix shows 30-day before/after impact, dismissed fix stays hidden", async () => {
  const { host, btn } = await fullBell({
    fixes: [
      {
        repository: "acme/web", fixId: "issue-checks", pain: "not_done", kind: "issue",
        title: "Add issue template", summary: "Prompt for checks.", source: "https://maku.build/docs/",
        state: "sent", url: "https://github.com/acme/web/issues/99",
      },
      {
        repository: "acme/web", fixId: "rule-scope", pain: "off_course", kind: "rule",
        title: "Add scope rule", summary: "Keep edits scoped.", source: "https://maku.build/docs/",
        state: "merged", url: "https://github.com/acme/web/pull/42",
        impact: { beforePain: 5, beforeTotal: 14, afterPain: 2, afterTotal: 11, helped: true, summary: "Off course: 5 of 14 tasks before, 2 of 11 after." },
      },
      {
        repository: "acme/web", fixId: "old-dismissed", pain: "stopped", kind: "issue",
        title: "Should not render", summary: "Dismissed.", source: "https://maku.build/docs/",
        state: "dismissed",
      },
    ],
  });
  expect(btn).not.toBeNull();
  expect(btn!.hasAttribute("data-new")).toBe(false);
  btn!.click();
  expect(host.querySelector<HTMLAnchorElement>("a[href='https://github.com/acme/web/issues/99']")?.textContent).toBe("Open issue ↗");
  expect(host.textContent).toContain("Off course: 5 of 14 tasks before, 2 of 11 after.");
  expect(host.querySelector<HTMLAnchorElement>("a[href='https://github.com/acme/web/pull/42']")?.textContent).toBe("Open PR ↗");
  expect(host.textContent).not.toContain("Should not render");
});

test("R13: day-one readiness findings render with dot and dismiss calls POST /api/advice/readiness/dismiss", async () => {
  const { host, btn, sent } = await fullBell({
    readiness: [{
      repository: "acme/new-repo",
      findings: [
        { id: "no-agents-md", title: "No AGENTS.md", detail: "Add build and test commands so agents know how to verify work." },
        { id: "no-checks", title: "No declared checks", detail: "Declare checks in .github/maku.yaml." },
      ],
    }],
  });
  expect(btn).not.toBeNull();
  expect(btn!.hasAttribute("data-new")).toBe(true);
  btn!.click();
  expect(host.querySelector("h2")!.textContent).toBe("Day-one readiness");
  expect(host.textContent).toContain("acme/new-repo");
  expect(host.textContent).toContain("No AGENTS.md");
  expect(host.textContent).toContain("Add build and test commands so agents know how to verify work.");
  expect(host.textContent).toContain("No declared checks");

  host.querySelector<HTMLButtonElement>("[data-act=bell-readiness-dismiss]")!.click();
  await settle(); await settle();
  expect(sent).toEqual([{ url: "/api/advice/readiness/dismiss", method: "POST", body: { repository: "acme/new-repo" } }]);
  expect(host.querySelector("[data-act=bell-readiness-dismiss]")).toBeNull();
  expect(btn!.hasAttribute("data-new")).toBe(false);
});

test("R14 & Stage 3: maintainer skill suggestions, trusted imports, and public skills link render safely", async () => {
  const xss = `<img src=x onerror="window.__xss=1">`;
  const { host, btn } = await fullBell({
    skills: {
      repositories: [{
        repository: "acme/infra",
        cards: [{ key: "ci-fmt", rule: "ci_check", title: `Format ${xss}`, suggestion: "Add a terraform fmt skill." }],
        imports: [{
          repo: "trusted/skills", commit: "abcdef1234567890", path: "terraform/SKILL.md",
          name: "terraform-plan", description: `Safe plan checks ${xss}`, matchedOn: "terraform",
          roles: ["implementer"], draft: { title: "skill: import terraform-plan", body: "source: trusted/skills@abcdef1" },
        }],
        publicSkills: { label: "Browse public Terraform skills on GitHub", url: "https://github.com/search?q=terraform+SKILL.md&type=code" },
      }],
      publicSkills: { label: "Malicious link", url: "javascript:alert(1)" },
    },
  });
  expect(btn).not.toBeNull();
  expect(btn!.hasAttribute("data-new")).toBe(false);
  btn!.click();
  expect(host.querySelector("h2")!.textContent).toBe("Skills for maintainers");
  const skillsLinks = [...host.querySelectorAll<HTMLAnchorElement>("a[href='/policies/acme/infra?tab=skills']")];
  expect(skillsLinks.length).toBeGreaterThanOrEqual(2);
  expect(host.textContent).toContain("terraform-plan");
  expect(host.textContent).toContain("trusted/skills@abcdef1");
  expect(host.querySelector<HTMLButtonElement>("[data-act=bell-skill-copy]")).not.toBeNull();

  const pubLink = host.querySelector<HTMLAnchorElement>("a[href='https://github.com/search?q=terraform+SKILL.md&type=code']");
  expect(pubLink).not.toBeNull();
  expect(pubLink!.textContent).toBe("Browse public Terraform skills on GitHub ↗");
  expect(pubLink!.target).toBe("_blank");
  expect(pubLink!.rel).toBe("noopener noreferrer");

  // XSS & non-https safety: zero injected elements, zero javascript: hrefs.
  expect(host.querySelector("img")).toBeNull();
  expect(host.querySelector("a[href^='javascript:']")).toBeNull();
});

test("R13: failed readiness dismiss keeps findings and displays inline error", async () => {
  const { host, btn } = await fullBell({
    readiness: [{ repository: "acme/new-repo", findings: [{ id: "no-agents-md", title: "No AGENTS.md", detail: "Add build commands." }] }],
    onPost: () => new Response("no", { status: 503 }),
  });
  btn!.click();
  host.querySelector<HTMLButtonElement>("[data-act=bell-readiness-dismiss]")!.click();
  await settle(); await settle();
  expect(host.querySelector(".bell-error")?.textContent).toBe("That was not saved. Try again.");
  expect(host.querySelector("[data-act=bell-readiness-dismiss]")).not.toBeNull();
});

test("Stage 3: top-level public skills search link shows the bell on its own", async () => {
  const { host, btn } = await fullBell({
    skills: {
      repositories: [],
      publicSkills: { label: "Browse public Terraform skills on GitHub", url: "https://github.com/search?q=terraform+SKILL.md" },
    },
  });
  expect(btn).not.toBeNull();
  expect(btn!.hasAttribute("data-new")).toBe(false);
  btn!.click();
  const link = host.querySelector<HTMLAnchorElement>("a[href='https://github.com/search?q=terraform+SKILL.md']");
  expect(link?.textContent).toBe("Browse public Terraform skills on GitHub ↗");
});
