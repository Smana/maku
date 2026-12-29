// SPDX-License-Identifier: Apache-2.0
// @vitest-environment jsdom
import { beforeEach, expect, test, vi } from "vitest";
import { mountBell } from "../src/bell";
import { tipsChanged } from "../src/advice-api";
import { mountSettings } from "../src/settings";

const settle = () => new Promise((r) => setTimeout(r));
const tip = (over: object) => ({ repository: "acme/web", entry: "scope", pain: "off_course", line: "Say what to leave alone.", source: "https://maku.build/docs/", state: "open", kept: false, new: false, at: "2027-04-02T10:00:00Z", ...over });
const line = (over: object) => ({ repository: "acme/web", entry: "repeated-off-course", pain: "off_course", count: 4, new: false, ...over });
beforeEach(() => localStorage.clear());
async function bell(tips: object[], on = true, repeated: object[] = []) {
  const sent: { url: string; body?: unknown }[] = [], asked: string[] = [];
  const get = (async (url: string, init?: RequestInit) => {
    if (init?.method === "PUT" || init?.method === "POST") {
      sent.push({ url: String(url), body: init.body ? JSON.parse(String(init.body)) : undefined });
      return new Response(null, { status: 204 });
    }
    const body = String(url).includes("/api/install") ? { unsafe: [], version: "t", capabilities: { recommendations: on } } : { tips, repeated, ask: true, start: true };
    asked.push(String(url));
    return new Response(JSON.stringify(body), { status: 200 });
  }) as typeof fetch;
  const host = document.createElement("div");
  document.body.replaceChildren(host);
  mountBell(host, get);
  const kept = !host.querySelector<HTMLElement>(".bell")!.hidden; // before anything has answered
  await settle(); await settle();
  return { host, get, sent, asked, kept, btn: host.querySelector<HTMLButtonElement>("[data-act=bell]") };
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

test("a problem that repeats is one line, to the repository's suggestions, and can be hidden", async () => {
  const { host, btn, sent } = await bell([], true, [line({ new: true })]);
  expect(btn!.hasAttribute("data-new")).toBe(true);
  btn!.click();
  await settle();
  expect(sent.map((s) => s.url)).toEqual(["/api/advice/seen"]);
  expect(btn!.hasAttribute("data-new")).toBe(false);
  const said = host.querySelector(".bell-panel li")!;
  expect(said.textContent).toContain("4 tasks on acme/web went off course in the last 30 days, yours among them.");
  expect(said.querySelector("a")?.getAttribute("href")).toBe("/policies/acme/web?tab=suggestions");
  expect(host.textContent).not.toContain("Only you see"); // whoever had one of the tasks sees it too
  host.querySelector<HTMLButtonElement>("[data-act=bell-hide]")!.click();
  await settle(); await settle();
  expect(sent.at(-1)).toEqual({ url: "/api/advice/tips", body: { repository: "acme/web", entry: "repeated-off-course", act: "dismissed" } });
  expect(document.activeElement?.textContent).toBe("Hidden from your bell for 90 days.");
});

test("the problems come before the tips, which are the person's own", async () => {
  const { host } = await bell([tip({})], true, [line({})]);
  expect([...host.querySelectorAll(".bell-panel h2")].map((h) => h.textContent)).toEqual(["Problems that repeat", "Open"]);
  expect(host.querySelector("h2 + ul + *, section + .hint")?.textContent).toBe("Only you see these tips.");
});

test("a page's two bells share one request", async () => {
  const { get, asked } = await bell([tip({})]);
  asked.length = 0;
  const host = document.createElement("div");
  mountBell(host, get);
  mountBell(host, get);
  await settle(); await settle();
  expect(host.querySelectorAll("[data-act=bell]")).toHaveLength(2);
  expect(asked.filter((u) => u === "/api/advice")).toHaveLength(1);
  document.dispatchEvent(new Event(tipsChanged)); // a change is read again
  await settle();
  expect(asked.filter((u) => u === "/api/advice")).toHaveLength(2);
});

test("acting in one bell syncs the other bell while keeping its own notice focused", async () => {
  let tips = [tip({})];
  const get = (async (url: string, init?: RequestInit) => {
    if (init?.method === "POST") {
      tips = [];
      return new Response(null, { status: 204 });
    }
    const body = String(url).includes("/api/install") ? { unsafe: [], version: "t", capabilities: { recommendations: true } } : { tips, repeated: [], ask: true, start: true };
    return new Response(JSON.stringify(body), { status: 200 });
  }) as typeof fetch;
  const host = document.createElement("div");
  document.body.replaceChildren(host);
  mountBell(host, get);
  mountBell(host, get);
  await settle(); await settle();
  const [first, second] = [...host.querySelectorAll<HTMLElement>(".bell")];
  first.querySelector<HTMLButtonElement>("[data-act=bell]")!.click();
  first.querySelector<HTMLButtonElement>("[data-act=bell-dismiss]")!.click();
  await settle(); await settle(); await settle();
  expect(first.querySelector("[role=status]")!.textContent).toBe("Dismissed.");
  expect(document.activeElement).toBe(first.querySelector("[role=status]"));
  expect(second.querySelector("[data-act=bell-dismiss]")).toBeNull();
});

test("blocked localStorage never removes the bell", async () => {
  const getItem = vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => { throw new Error("blocked"); });
  const setItem = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => { throw new Error("blocked"); });
  const removeItem = vi.spyOn(Storage.prototype, "removeItem").mockImplementation(() => { throw new Error("blocked"); });
  try {
    expect((await bell([tip({})])).btn).not.toBeNull();
    expect((await bell([])).btn).toBeNull();
  } finally {
    getItem.mockRestore();
    setItem.mockRestore();
    removeItem.mockRestore();
  }
});

test("the header keeps the bell's place from the last page, until it has nothing to say", async () => {
  expect((await bell([tip({})])).kept).toBe(false);
  expect((await bell([])).kept).toBe(true);
  expect((await bell([])).kept).toBe(false);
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
      return new Response(JSON.stringify({ tips: [], repeated: [], ask: true, start: false }), { status: 200 });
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
    return new Response(JSON.stringify(String(url).includes("/api/install") ? { unsafe: [], version: "t", capabilities: { recommendations: true } } : { tips: [tip({})], repeated: [], ask: true, start: true }), { status: 200 });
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
