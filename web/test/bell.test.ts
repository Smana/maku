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
