// SPDX-License-Identifier: Apache-2.0
// @vitest-environment jsdom

// A repository's Suggestions tab: fixes for a problem that repeats, setup checks, skills, routines.

import { afterEach, expect, test } from "vitest";
import { mountIndex } from "../src/policies-index";
import { repositoryPage, tabOf } from "../src/repository-page";

const answer = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
const settle = async () => { for (let i = 0; i < 8; i++) await new Promise((r) => setTimeout(r)); };

const fix = { repository: "acme/web", fixId: "agents-scope", pain: "off_course", kind: "rule", title: "Add scope guidance to AGENTS.md", summary: "", text: "Confirm the stated scope first.", source: "https://maku.build/docs/", state: "open", taskCount: 3 };
const check = { id: "no_agents_md", title: "No AGENTS.md", detail: "Add an AGENTS.md with repository conventions.", source: "https://maku.build/docs/use/" };
const card = { key: "remove_unloaded:charts", rule: "remove_unloaded", suggestion: "Remove charts: offered 20 times in 60 days, never loaded", model: false, removal: true, evidence: [], ids: ["skill:charts"] };
const routine = { repository: "acme/web", routine: "renovate-red", probeKind: "renovate-red", count: 3, refs: [12] };

type Answer = unknown | (() => Response | Promise<Response>);
interface Install { fixes?: Answer; checks?: Answer; skills?: Answer; routines?: Answer; act?: () => Response; caps?: Record<string, boolean>; search?: string }

async function open(o: Install) {
  history.replaceState(null, "", `/policies/acme/web${o.search ?? "?tab=suggestions"}`);
  const asked: string[] = [];
  const sent: { url: string; body: unknown }[] = [];
  const reply = (a: Answer, none: unknown) => typeof a === "function" ? (a as () => Response)() : answer(a ?? none);
  const app = document.createElement("div");
  document.body.replaceChildren(app);
  await repositoryPage(app, "acme/web", (async (url: string, init?: RequestInit) => {
    if (init?.method === "POST") {
      sent.push({ url, body: JSON.parse(String(init.body)) });
      return o.act?.() ?? new Response(null, { status: 204 });
    }
    asked.push(url);
    if (url === "/api/install") return answer({ unsafe: [], capabilities: { policies: false, skills: true, recommendations: true, ...o.caps } });
    if (url === "/api/advice/fixes?repository=acme%2Fweb") return reply(o.fixes, { fixes: [] });
    if (url === "/api/advice/readiness?repository=acme%2Fweb") return reply(o.checks, { findings: [] });
    if (url === "/api/skills/recommendations?repo=acme%2Fweb") return reply(o.skills, { enabled: true, viewer: { maintainer: true }, cards: [] });
    if (url === "/api/routines/suggestions?repository=acme%2Fweb") return reply(o.routines, { suggestions: [] });
    return answer({}, 404);
  }) as unknown as typeof fetch);
  await settle();
  const panel = app.querySelector<HTMLElement>(".repository-suggestions");
  return {
    app, asked, sent, panel: panel!,
    headings: () => [...panel!.querySelectorAll("h2")].map((h) => h.textContent),
    press: async (act: string) => { panel!.querySelector<HTMLButtonElement>(`[data-act=${act}]`)!.click(); await settle(); },
  };
}

afterEach(() => history.replaceState(null, "", "/"));

test("the tab is there when recommendations or skills are on, and reads nothing until it opens", async () => {
  const { app, asked } = await open({ search: "" });
  const tabs = [...app.querySelectorAll<HTMLAnchorElement>(".page-tabs a")];
  expect(tabs.map((a) => a.textContent)).toEqual(["Skills", "Suggestions"]);
  expect(tabs[1].getAttribute("href")).toBe("/policies/acme/web?tab=suggestions");
  expect(tabOf("?tab=suggestions", "")).toBe("suggestions");
  expect(asked.filter((u) => u.startsWith("/api/advice/") || u.startsWith("/api/routines") || u.startsWith("/api/skills/rec"))).toEqual([]);
  tabs[1].click();
  await settle();
  expect(asked).toContain("/api/advice/fixes?repository=acme%2Fweb");

  const off = await open({ search: "", caps: { policies: true, skills: false, recommendations: false } });
  expect([...off.app.querySelectorAll(".page-tabs a")].map((a) => a.textContent)).not.toContain("Suggestions");
});

test("with recommendations off it asks for the skills only", async () => {
  const { asked, headings } = await open({ caps: { recommendations: false }, skills: { enabled: true, viewer: { maintainer: true }, cards: [card] } });
  expect(headings()).toEqual(["Skills"]);
  expect(asked.some((u) => u.startsWith("/api/advice/") || u.startsWith("/api/routines"))).toBe(false);
});

test("the four kinds come in one order, whichever answers first, and nothing shown moves", async () => {
  let late!: (r: Response) => void;
  const { panel, headings } = await open({
    fixes: () => new Promise<Response>((r) => { late = r; }), checks: { findings: [check] },
    skills: { enabled: true, viewer: { maintainer: true }, cards: [card] }, routines: { suggestions: [routine] },
  });
  expect(headings()).toEqual([]); // the first section is still read: showing the others would push them down later
  expect(panel.querySelector(".skeleton")).not.toBeNull();
  late(answer({ fixes: [fix] }));
  await settle();
  expect(headings()).toEqual(["Problems that repeat", "Setup checks", "Skills", "Upkeep routines"]);
  expect(panel.querySelector(".skeleton")).toBeNull();
});

test("a repeated problem says what is sent, what it links and who sees it, then sends it", async () => {
  const { panel, sent, press } = await open({ fixes: { fixes: [fix] }, act: () => answer({ status: "sent", kind: "rule", url: "https://github.com/acme/web/pull/7" }) });
  const text = panel.querySelector(".rec-card")!.textContent!;
  expect(text).toContain("3 tasks went off course in the last 30 days");
  expect(text).toContain("Confirm the stated scope first.");
  expect(text).toContain("links the 3 tasks and names nobody");
  expect(text).toContain("Only the people who started one of them see this");
  expect(panel.querySelector("[data-act=suggestion-hide]")).toBeNull(); // not a maintainer
  await press("fix-send");
  expect(sent).toEqual([{ url: "/api/advice/fixes", body: { repository: "acme/web", fixId: "agents-scope", act: "send" } }]);
  const said = panel.querySelector<HTMLElement>(".suggestion-done")!;
  expect(said.textContent).toContain("Sent to the maintainers.");
  expect(said.querySelector("a")?.getAttribute("href")).toBe("https://github.com/acme/web/pull/7");
  expect(document.activeElement).toBe(said);
  expect(panel.querySelector(".rec-card")).toBeNull();
});

test("a rule the repository already has is not called sent", async () => {
  const { panel, press } = await open({ fixes: { fixes: [fix] }, act: () => answer({ status: "already", kind: "rule" }) });
  await press("fix-send");
  expect(panel.querySelector(".suggestion-done")?.textContent).toBe("AGENTS.md already has this rule. Nothing was sent.");
});

test("a refused send keeps the card and gives the reason; a failed one says to try again", async () => {
  const reason = "The maintainers of this repository have dismissed this suggestion.";
  for (const [r, want] of [[new Response(`${reason}\n`, { status: 409 }), reason], [new Response("recommendations unavailable\n", { status: 503 }), "That was not saved. Try again."]] as const) {
    const { panel, press } = await open({ fixes: { fixes: [fix] }, act: () => r });
    await press("fix-send");
    const btn = panel.querySelector<HTMLButtonElement>("[data-act=fix-send]")!;
    expect(panel.querySelector(".rec-card .suggestion-failed")?.textContent).toBe(want);
    expect(btn.disabled).toBe(false);
    expect(document.activeElement).toBe(btn);
  }
});

test("a maintainer hides a suggestion from everyone, and the page says so where it was", async () => {
  const hidden = "Hidden from everyone on this repository for 90 days.";
  const one = await open({ fixes: { fixes: [{ ...fix, canDismiss: true }] } });
  await one.press("suggestion-hide");
  expect(one.sent).toEqual([{ url: "/api/advice/fixes", body: { repository: "acme/web", fixId: "agents-scope", act: "dismiss" } }]);
  expect(one.panel.querySelector(".suggestion-done")?.textContent).toBe(hidden);

  const two = await open({ checks: { findings: [check] } });
  expect(two.panel.querySelector(".rec-card a")?.getAttribute("href")).toBe("https://maku.build/docs/use/");
  await two.press("suggestion-hide");
  expect(two.sent).toEqual([{ url: "/api/advice/readiness/dismiss", body: { repository: "acme/web" } }]);
  expect(document.activeElement?.textContent).toBe(hidden);

  const three = await open({ skills: { enabled: true, viewer: { maintainer: true }, cards: [card] }, act: () => answer({ dismissed: true }) });
  await three.press("rec-dismiss");
  expect(three.sent[0].url).toBe("/api/skills/recommendations/dismiss");
  expect(document.activeElement?.textContent).toBe(hidden);

  const four = await open({ routines: { suggestions: [routine] }, act: () => answer({}) });
  expect(four.panel.querySelector("a.primary")?.getAttribute("href")).toBe("/routines/acme/web/renovate-red/edit?from=catalog");
  await four.press("suggestion-dismiss");
  expect(four.sent[0].url).toBe("/api/routines/acme/web/renovate-red/suggestion/dismiss");
  expect(document.activeElement?.textContent).toBe(hidden);
});

test("a failed dismiss on a skill card stays on the card with focus", async () => {
  const { panel, press } = await open({ skills: { enabled: true, viewer: { maintainer: true }, cards: [card] }, act: () => answer({}, 503) });
  await press("rec-dismiss");
  const btn = panel.querySelector<HTMLButtonElement>("[data-act=rec-dismiss]")!;
  expect(panel.querySelector(".rec-card .suggestion-failed")?.textContent).toBe("That was not saved. Try again.");
  expect(btn.disabled).toBe(false);
  expect(document.activeElement).toBe(btn);
});

test("a sent fix links to GitHub, and a merged one gives the counts with no verdict", async () => {
  const outcome = "Off course: 3 of 10 finished tasks before, fewer than 3 of 20 after.";
  const { panel } = await open({ fixes: { fixes: [
    { ...fix, state: "sent", url: "https://github.com/acme/web/pull/7", sentAt: "2026-12-20T10:00:00Z" },
    { ...fix, fixId: "budget-scoping", kind: "issue", state: "merged", url: "https://github.com/acme/web/issues/8", mergedAt: "2026-11-20T10:00:00Z", outcome },
  ] } });
  const [sent, merged] = [...panel.querySelectorAll(".rec-card")];
  expect(sent.textContent).toContain("Sent to the maintainers on 20 Dec");
  expect(sent.querySelector("a")?.getAttribute("href")).toBe("https://github.com/acme/web/pull/7");
  expect(sent.querySelector("button")).toBeNull();
  expect(merged.textContent).toContain(outcome);
  expect(merged.textContent).toContain("Some drop is normal");
  expect(merged.textContent).not.toMatch(/helped|no change/i);
});

test("a routine's card starts with the work it found, not with the repository's own name", async () => {
  const { panel } = await open({ routines: { suggestions: [routine] } });
  const said = panel.querySelector(".rec-card p")!;
  expect(said.textContent).toBe("3 Renovate pull requests have failed checks for more than a day. The renovate-red routine works on these.");
  expect(panel.querySelector(".rec-evidence a")?.getAttribute("href")).toBe("https://github.com/acme/web/pull/12");
  expect(panel.querySelector(".rec-actions .hint")?.textContent).toBe("Not now hides it from everyone on this repository for 90 days.");
});

test("nothing to suggest says what would bring something", async () => {
  const { panel } = await open({});
  expect(panel.querySelector(".empty-state h2")?.textContent).toBe("Nothing to suggest right now");
});

test("a section that cannot be read says so, retries, and leaves the others", async () => {
  let down = true;
  const { panel, headings, press } = await open({
    fixes: () => down ? answer({}, 503) : answer({ fixes: [fix] }), checks: { findings: [check] },
    routines: () => answer({ error: "routines_unavailable" }, 404), // the install has no routines: nothing to say
  });
  expect(panel.querySelector(".fetch-error")?.textContent).toContain("The repeated problems could not be read.");
  expect(headings()).toEqual(["Setup checks"]);
  down = false;
  await press("retry");
  expect(headings()).toEqual(["Problems that repeat", "Setup checks"]);
});

test("the index lists the repositories linking to ?tab=suggestions when policies and skills are off and recommendations on", async () => {
  const app = document.createElement("div");
  await mountIndex(app, (async (url: string) => url === "/api/install" ? answer({ unsafe: [], capabilities: { policies: false, skills: false, recommendations: true } })
    : answer({ repositories: ["acme/web"] })) as unknown as typeof fetch);
  expect(app.querySelector(".repo-skills-index a")?.getAttribute("href")).toBe("/policies/acme/web?tab=suggestions");
});
