// SPDX-License-Identifier: Apache-2.0
// @vitest-environment jsdom
import { expect, test } from "vitest";
import { mountRoutineSuggestion } from "../src/routine-suggest";

const settle = () => new Promise((r) => setTimeout(r));
const red = { repository: "acme/web", routine: "renovate-red", probeKind: "renovate-red", count: 3, refs: [12, 15] };
const gaps = { repository: "acme/kb", routine: "kb-gaps", probeKind: "issues", count: 2, refs: [4] };
async function page(suggestions: object[], write = 200, read = 200) {
  const sent: string[] = [];
  const root = mountRoutineSuggestion((async (url: string, init?: RequestInit) => {
    if (init?.method === "POST") { sent.push(String(url)); return new Response("{}", { status: write }); }
    return new Response(JSON.stringify({ suggestions }), { status: read });
  }) as typeof fetch);
  document.body.replaceChildren(root);
  await settle();
  return { root, sent, notNow: async () => { root.querySelector<HTMLButtonElement>("[data-act=suggestion-dismiss]")!.click(); await settle(); } };
}

test("it shows one routine, the work it would find, and where to set it up", async () => {
  const { root } = await page([red, gaps]);
  expect(root.textContent).toContain("3 Renovate pull requests have failed checks for more than a day.");
  expect(root.textContent).not.toContain("acme/kb");
  expect([...root.querySelectorAll("a")].map((a) => a.getAttribute("href"))).toEqual([
    "https://github.com/acme/web/pull/12", "https://github.com/acme/web/pull/15", "/routines/acme/web/renovate-red/edit?from=catalog"]);
});

test("not now brings the next one, then keeps a focused status message", async () => {
  const { root, sent, notNow } = await page([red, gaps]);
  await notNow();
  expect(sent).toEqual(["/api/routines/acme/web/renovate-red/suggestion/dismiss"]);
  expect(root.textContent).toContain("acme/kb");
  await notNow();
  const status = root.querySelector<HTMLElement>('[role="status"]');
  expect(root.hidden).toBe(false);
  expect(status?.textContent).toBe("Hidden from everyone on this repository for 90 days.");
  expect(document.activeElement).toBe(status);
});

test("a failed not now keeps the line and says so", async () => {
  const { root, notNow } = await page([red], 503);
  await notNow();
  expect(root.textContent).toContain("That was not saved. Try again.");
  expect(root.hidden).toBe(false);
});

test("nothing to suggest, an unknown probe or no answer shows nothing", async () => {
  for (const { root } of [await page([]), await page([{ ...red, probeKind: "later" }]), await page([red], 200, 404)]) expect(root.hidden).toBe(true);
});

test("repository path segments are encoded in links and dismiss calls", async () => {
  const { root, sent, notNow } = await page([{ ...red, repository: "acme/web app" }]);
  expect([...root.querySelectorAll("a")].map((a) => a.getAttribute("href"))).toEqual([
    "https://github.com/acme/web%20app/pull/12",
    "https://github.com/acme/web%20app/pull/15",
    "/routines/acme/web%20app/renovate-red/edit?from=catalog",
  ]);
  await notNow();
  expect(sent).toEqual(["/api/routines/acme/web%20app/renovate-red/suggestion/dismiss"]);
});
