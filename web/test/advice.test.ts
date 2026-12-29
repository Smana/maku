// SPDX-License-Identifier: Apache-2.0
// @vitest-environment jsdom
import { expect, test } from "vitest";
import { mountAdvice } from "../src/advice";

const tip = { repository: "acme/web", entry: "scope", pain: "off_course", line: "Next time, say what to leave alone: a path or a feature.",
  insert: "Leave alone: ", source: "https://maku.build/docs/", state: "open", kept: false, new: true, at: "2027-04-02T10:00:00Z" };
const json = (v: unknown) => new Response(JSON.stringify(v), { status: 200, headers: { "Content-Type": "application/json" } });
const settle = () => new Promise((r) => setTimeout(r));

function page(first: unknown, after: unknown = { ask: false, answer: "off_course", tip }) {
  const sent: { url: string; body: unknown }[] = [];
  const get = (async (url: string, init?: RequestInit) => {
    if (!init?.method || init.method === "GET") return json(first);
    sent.push({ url: String(url), body: JSON.parse(String(init.body)) });
    return String(url).endsWith("/tips") ? new Response(null, { status: 204 }) : json(after);
  }) as typeof fetch;
  const a = mountAdvice("k3f7a2qz", get);
  document.body.replaceChildren(a.el);
  a.load();
  return { a, sent };
}
const press = (name: string) => [...document.querySelectorAll("button")].find((b) => (b.getAttribute("aria-label") ?? b.textContent) === name)!.click();

test("a task that went well shows nothing", async () => {
  const { a } = page({ ask: false });
  await settle();
  expect(a.el.hidden).toBe(true);
});

test("one tap answers, and the tip takes the question's place", async () => {
  const { a, sent } = page({ ask: true, why: "closed" });
  await settle();
  expect(a.el.textContent).toContain("The pull request was closed without merging. What went wrong?");
  press("Off course");
  await settle();
  expect(sent[0]).toEqual({ url: "/api/rooms/k3f7a2qz/advice", body: { answer: "off_course" } });
  expect(a.el.textContent).toContain(tip.line);
  expect(a.el.textContent).not.toContain("What went wrong?");
});

test("nothing was wrong ends the question with no tip", async () => {
  const { a, sent } = page({ ask: true, why: "human_commits" }, { ask: false, answer: "fine" });
  await settle();
  expect(a.el.textContent).toContain("Someone pushed commits to the pull request. What went wrong?");
  press("Nothing was wrong");
  await settle();
  expect(sent[0]).toEqual({ url: "/api/rooms/k3f7a2qz/advice", body: { answer: "fine" } });
  expect(a.el.hidden).toBe(true);
});

test("closing the question leaves nothing", async () => {
  const { a, sent } = page({ ask: true }, { ask: false, answer: "closed" });
  await settle();
  press("Close the question");
  await settle();
  expect(sent[0].body).toEqual({ answer: "closed" });
  expect(a.el.hidden).toBe(true);
});

test("a tip is kept or dismissed, with a Change link when answered", async () => {
  const { a, sent } = page({ ask: false, answer: "off_course", tip });
  await settle();
  press("Add to my next task");
  await settle();
  expect(sent[0].body).toEqual({ repository: "acme/web", entry: "scope", act: "kept", room: "k3f7a2qz" });
  expect(a.el.textContent).toContain("It will be in your next request on acme/web.");
  expect(a.el.textContent).toContain("Change");
  press("Change");
  expect(a.el.textContent).toContain("What went wrong?");
  press("Cancel changing the answer");
  expect(a.el.textContent).toContain("It will be in your next request on acme/web.");
});

test("something else shows Noted. with a Change link", async () => {
  const { a, sent } = page({ ask: false, answer: "other" }, { ask: false, answer: "not_done", tip });
  await settle();
  expect(a.el.textContent).toContain("Noted.");
  press("Change");
  expect(a.el.textContent).toContain("What went wrong?");
  press("Not really done");
  await settle();
  expect(sent[0].body).toEqual({ answer: "not_done" });
  expect(a.el.textContent).toContain(tip.line);
});

test("a stopped tip offers no Change link", async () => {
  const { a } = page({ ask: false, answer: "stopped", tip: { ...tip, pain: "stopped" } });
  await settle();
  expect(a.el.textContent).toContain(tip.line);
  expect(a.el.textContent).not.toContain("Change");
});

test("a broker that fails shows nothing", async () => {
  const a = mountAdvice("k3f7a2qz", (async () => new Response("", { status: 503 })) as typeof fetch);
  a.load();
  await settle();
  expect(a.el.hidden).toBe(true);
});
