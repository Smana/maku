import { afterEach, describe, expect, it } from "vitest";
import { ensureSkipLink, mountPrimaryNav, mountRoutinesLink, mountSettingsLink } from "../src/settingslink";
import { mountRoom } from "../src/room";
import { listRooms } from "../src/view";
import { FakeSocket } from "./fakes";

const theme = { mode: "light" as const, cycle: () => "light" as const };

afterEach(() => {
  document.querySelector(".skip-link")?.remove();
});

describe("mountSettingsLink", () => {
  it("appends one labelled link to /settings using the 16×16 1.5px gear icon", () => {
    const host = document.createElement("header");
    const a = mountSettingsLink(host);
    expect(host.querySelectorAll("a.settings-link")).toHaveLength(1);
    expect(a.getAttribute("href")).toBe("/settings");
    expect(a.textContent).toContain("Settings");
    const svg = a.querySelector("svg");
    expect(svg?.getAttribute("aria-hidden")).toBe("true");
    expect(svg?.getAttribute("viewBox")).toBe("0 0 16 16");
    expect(svg?.getAttribute("stroke-width")).toBe("1.5");
    expect(svg?.getAttribute("class")).toBe("icon icon-gear");
  });

  it("appears when the settings API is available", async () => {
    const host = document.createElement("header");
    const get = () => Promise.resolve(new Response("{}", { status: 200 }));
    const a = mountSettingsLink(host, "/settings", get as typeof fetch);
    expect(a.hidden).toBe(true);
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(a.hidden).toBe(false);
  });

  it("stays hidden from a caller who maintains no repository (developer review gap 10)", async () => {
    const host = document.createElement("header");
    const body = JSON.stringify({ repositories: ["acme/api"], maintains: [] });
    const get = () => Promise.resolve(new Response(body, { status: 200 }));
    const a = mountSettingsLink(host, "/settings", get as typeof fetch);
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(a.hidden).toBe(true);
  });

  it("appears for a maintainer", async () => {
    const host = document.createElement("header");
    const body = JSON.stringify({ repositories: ["acme/api"], maintains: ["acme/api"] });
    const get = () => Promise.resolve(new Response(body, { status: 200 }));
    const a = mountSettingsLink(host, "/settings", get as typeof fetch);
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(a.hidden).toBe(false);
  });

  it("stays hidden when the settings API is unavailable", async () => {
    const host = document.createElement("header");
    const get = () => Promise.resolve(new Response("", { status: 404 }));
    const a = mountSettingsLink(host, "/settings", get as typeof fetch);
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(a.hidden).toBe(true);
  });
});

describe("the Settings link in the page headers", () => {
  it("is in the room page's header", () => {
    const app = document.createElement("div");
    mountRoom(app, "3kq7x2ma", theme, { socket: (url) => new FakeSocket(url), random: () => 0 });
    expect(app.querySelector(".page-header a.settings-link")?.getAttribute("href")).toBe("/settings");
  });

  it("is in the rooms list's header alongside Routines", async () => {
    const app = document.createElement("div");
    await listRooms(app, (() => Promise.resolve(new Response(JSON.stringify([])))) as typeof fetch, {}, theme);
    expect(app.querySelector(".page-header a.settings-link")?.getAttribute("href")).toBe("/settings");
    expect(app.querySelector(".page-header a.routines-link")?.getAttribute("href")).toBe("/routines");
  });

  it("mountRoutinesLink reveals when /api/routines succeeds and stays hidden on 404", async () => {
    const okHost = document.createElement("header");
    const okLink = mountRoutinesLink(okHost, "/routines", (() => Promise.resolve(new Response("{}", { status: 200 }))) as typeof fetch);
    expect(okLink.hidden).toBe(true);
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(okLink.hidden).toBe(false);

    const errHost = document.createElement("header");
    const errLink = mountRoutinesLink(errHost, "/routines", (() => Promise.resolve(new Response("", { status: 404 }))) as typeof fetch);
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(errLink.hidden).toBe(true);
  });
});

describe("mountPrimaryNav and ensureSkipLink", () => {
  it("mounts the four primary destinations in fixed order without requesting /api/learning", async () => {
    const requested: string[] = [];
    const ok = ((url: string) => {
      requested.push(String(url));
      return Promise.resolve(new Response("{}", { status: 200 }));
    }) as typeof fetch;
    const host = document.createElement("div");
    const nav = mountPrimaryNav(host, "rooms", ok);
    expect(nav.tagName).toBe("NAV");
    expect(nav.className).toBe("primary-nav");
    expect(nav.getAttribute("aria-label")).toBe("Primary");
    const links = [...nav.querySelectorAll<HTMLAnchorElement>("a")];
    expect(links.map((a) => [a.textContent, a.getAttribute("href")])).toEqual([
      ["Rooms", "/"],
      ["Routines", "/routines"],
      ["Learning", "/learning"],
      ["Settings", "/settings"],
    ]);
    expect(links[0].getAttribute("aria-current")).toBe("page");
    expect(links[0].querySelector("svg")?.getAttribute("class")).toBe("icon icon-rooms");
    expect(links[2].hidden).toBe(false);
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(links.every((a) => !a.hidden)).toBe(true);
    expect(requested.some((u) => u.includes("/api/learning"))).toBe(false);
  });

  it("keeps the active section visible immediately even if its probe fails", async () => {
    const fail = (() => Promise.reject(new Error("offline"))) as typeof fetch;
    for (const [section, sel] of [
      ["routines", "a.routines-link"],
      ["learning", "a.learning-link"],
      ["settings", "a.settings-link"],
    ] as const) {
      const host = document.createElement("div");
      const nav = mountPrimaryNav(host, section, fail);
      const active = nav.querySelector<HTMLAnchorElement>(sel)!;
      expect(active.hidden, section).toBe(false);
      expect(active.getAttribute("aria-current"), section).toBe("page");
      await new Promise((resolve) => setTimeout(resolve, 0));
      expect(active.hidden, `${section} after reject`).toBe(false);
    }
  });

  it("prepends one skip-to-main link on document.body without duplicating", () => {
    ensureSkipLink("main");
    ensureSkipLink("main");
    const links = document.body.querySelectorAll<HTMLAnchorElement>("a.skip-link");
    expect(links).toHaveLength(1);
    expect(document.body.firstElementChild).toBe(links[0]);
    expect(links[0].getAttribute("href")).toBe("#main");
    expect(links[0].textContent).toBe("Skip to main content");
  });
});

describe("the Settings link's colours", () => {
  it("uses the header's foreground, never a surface colour (it was invisible on v0.40.2's first candidate)", async () => {
    const { readFileSync } = await import("node:fs");
    const { join } = await import("node:path");
    const css = readFileSync(join(__dirname, "../src/app.css"), "utf8");
    const rule = css.match(/\.page-header \.settings-link \{[^}]*\}/)?.[0] ?? "";
    expect(rule).toMatch(/color: var\(--brand-header-foreground\)/);
    expect(rule).not.toMatch(/--muted/);
  });
});
