// SPDX-License-Identifier: Apache-2.0

import { afterEach, describe, expect, it, vi } from "vitest";
import { mountBottomBar, mountRoomBack } from "../src/bottombar";
import type { NavSection } from "../src/settingslink";

const theme = { mode: "light" as const, cycle: () => "light" as const };
const all = { projects: true, routines: true, policies: true };
afterEach(() => { vi.unstubAllGlobals(); document.body.replaceChildren(); });
const phone = (matches: boolean) => {
  const listeners: (() => void)[] = [];
  vi.stubGlobal("matchMedia", () => ({ matches, addEventListener: (_: string, f: () => void) => listeners.push(f) }));
  return () => listeners.forEach((f) => f());
};
const mount = async (capabilities: Record<string, boolean>, needs: () => Response, section: NavSection = "rooms") => {
  const get = vi.fn(async (url: string) => url === "/api/needs" ? needs() : new Response(JSON.stringify({ unsafe: [], capabilities })));
  const bar = mountBottomBar(document.body, section, get as unknown as typeof fetch, theme);
  await new Promise((r) => setTimeout(r, 0));
  return { bar, asked: () => get.mock.calls.filter(([u]) => u === "/api/needs").length };
};
const items = (n: number) => () => new Response(JSON.stringify({ items: Array(n).fill({}) }));
const words = (host: Element) => [...host.children].filter((e) => !(e as HTMLElement).hidden).map((e) => e.textContent);

describe("mountBottomBar", () => {
  it("holds Rooms, Routines, Repositories and More, and the rest under More", async () => {
    const { bar } = await mount(all, items(0));
    expect([bar.tagName, bar.getAttribute("aria-label")]).toEqual(["NAV", "Primary"]);
    expect(words(bar)).toEqual(["Rooms", "Routines", "Repositories", "More"]);
    bar.querySelector<HTMLButtonElement>('[data-act="bottom-more"]')!.click();
    expect(words(bar.querySelector(".bottom-more")!)).toEqual(["Projects", "System", "theme: light"]);
  });
  it("leaves out what the install does not enable", async () => {
    const { bar } = await mount({ policies: true }, items(0));
    expect(words(bar)).toEqual(["Rooms", "Repositories", "More"]);
    expect(words(bar.querySelector(".bottom-more")!)).toEqual(["System", "theme: light"]);
  });
  it("keeps Repositories visible when only skills are enabled", async () => {
    const { bar } = await mount({ policies: false, skills: true }, items(0));
    expect(words(bar)).toEqual(["Rooms", "Repositories", "More"]);
  });
  it.each([["rooms", "Rooms"], ["policies", "Repositories"], ["system", "More"]] as const)("on %s marks %s", async (section, text) => {
    const { bar } = await mount(all, items(0), section);
    expect([...bar.children].filter((e) => e.hasAttribute("aria-current")).map((e) => e.textContent)).toEqual([text]);
  });
  it.each([[0, "Rooms"], [1, "Rooms1, 1 needs you"], [3, "Rooms3, 3 need you"], [120, "Rooms99+, 120 need you"]])("with %i needs the first link reads %s", async (n, text) => {
    phone(true);
    const { bar, asked } = await mount(all, items(n));
    expect(bar.querySelector(".rooms-link")!.textContent).toBe(text);
    expect(asked()).toBe(1);
  });
  it.each([
    ["refuses", () => new Response("", { status: 404 })],
    ["answers no JSON", () => new Response("<html>")],
    ["cannot be reached", () => { throw new TypeError("Failed to fetch"); }],
  ])("shows no count when the broker %s", async (_, answer) => {
    phone(true);
    const { bar } = await mount(all, answer as () => Response);
    expect(bar.querySelector(".bottom-count")).toBeNull();
  });
  it("asks for the count only once the window is a phone's", async () => {
    const narrow = phone(false);
    const { bar, asked } = await mount(all, items(2));
    expect(asked()).toBe(0);
    narrow();
    await vi.waitFor(() => expect(bar.querySelector(".bottom-count")).not.toBeNull());
    expect(asked()).toBe(1);
  });
});

describe("mountRoomBack", () => {
  it("leads back to the list with the same count, and takes a newer one", async () => {
    phone(true);
    const header = document.createElement("header");
    const get = vi.fn(items(3));
    const set = mountRoomBack(header, get as unknown as typeof fetch);
    const link = header.querySelector<HTMLAnchorElement>("a.room-back")!;
    expect([link.getAttribute("href"), link.textContent]).toEqual(["/", "Rooms"]);
    await vi.waitFor(() => expect(link.textContent).toBe("Rooms3, 3 need you"));
    set(1);
    expect(link.textContent).toBe("Rooms1, 1 needs you");
    set(0);
    expect(link.querySelector(".bottom-count")).toBeNull();
  });
  it("keeps the newer count when the page's own read answers last", async () => {
    phone(true);
    const header = document.createElement("header");
    let answer!: (r: Response) => void;
    const set = mountRoomBack(header, (() => new Promise<Response>((r) => { answer = r; })) as unknown as typeof fetch);
    set(1);
    answer(items(9)());
    await new Promise((r) => setTimeout(r, 0));
    expect(header.textContent).toBe("Rooms1, 1 needs you");
  });
});
