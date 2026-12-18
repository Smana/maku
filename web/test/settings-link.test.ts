// SPDX-License-Identifier: Apache-2.0

import { afterEach, describe, expect, it } from "vitest";
import { ensureSkipLink, ensureSkipTo, mountPrimaryNav, mountSystemLink } from "../src/settingslink";
import { mountRoom } from "../src/room";
import { listRooms } from "../src/view";
import { FakeSocket } from "./fakes";

const theme = { mode: "light" as const, cycle: () => "light" as const };

afterEach(() => {
  document.querySelector(".skip-link")?.remove();
});

const installFetch = (capabilities: Record<string, boolean>, requested?: string[]) =>
  ((url: string) => {
    requested?.push(String(url));
    return Promise.resolve(new Response(JSON.stringify({ unsafe: [], capabilities }), { status: 200 }));
  }) as unknown as typeof fetch;

describe("mountSystemLink", () => {
  it("appends one compact gear icon link to /system, always visible, with accessible label", () => {
    const host = document.createElement("header");
    const a = mountSystemLink(host);
    expect(host.querySelectorAll("a.system-link")).toHaveLength(1);
    expect(a.getAttribute("href")).toBe("/system");
    expect(a.getAttribute("aria-label")).toBe("System");
    expect(a.title).toBe("System");
    expect(a.hidden).toBe(false);
    expect(a.getAttribute("aria-current")).toBeNull();
    const svg = a.querySelector("svg");
    expect(svg?.getAttribute("aria-hidden")).toBe("true");
    expect(svg?.getAttribute("viewBox")).toBe("0 0 16 16");
    expect(svg?.getAttribute("stroke-width")).toBe("1.5");
    expect(svg?.getAttribute("class")).toBe("icon icon-gear");
  });

  it("marks aria-current=page when active", () => {
    const host = document.createElement("header");
    const a = mountSystemLink(host, "/system", true);
    expect(a.getAttribute("aria-current")).toBe("page");
  });
});

describe("System and Primary nav in page headers", () => {
  it("mounts primary nav and always-visible System gear link in the room header", () => {
    const app = document.createElement("div");
    mountRoom(app, "3kq7x2ma", theme, { socket: (url) => new FakeSocket(url), random: () => 0 });
    expect(app.querySelector(".page-header a.system-link")?.getAttribute("href")).toBe("/system");
    expect(app.querySelector<HTMLAnchorElement>(".page-header a.system-link")?.hidden).toBe(false);
    expect(app.querySelector(".page-header nav.primary-nav a.policies-link")?.getAttribute("href")).toBe("/policies");
  });

  it("mounts primary nav and always-visible System gear link in the rooms list header", async () => {
    const app = document.createElement("div");
    await listRooms(app, (() => Promise.resolve(new Response(JSON.stringify([])))) as typeof fetch, {}, theme);
    expect(app.querySelector(".page-header a.system-link")?.getAttribute("href")).toBe("/system");
    expect(app.querySelector<HTMLAnchorElement>(".page-header a.system-link")?.hidden).toBe(false);
    expect(app.querySelector(".page-header a.routines-link")?.getAttribute("href")).toBe("/routines");
    expect(app.querySelector(".page-header a.policies-link")?.getAttribute("href")).toBe("/policies");
    expect(app.querySelector(".page-header a.learning-link")?.getAttribute("href")).toBe("/learning");
  });
});

describe("mountPrimaryNav and ensureSkipLink", () => {
  it("mounts Rooms · Projects · Routines · Policies · Learning in fixed order using one single /api/install probe", async () => {
    const requested: string[] = [];
    const get = installFetch({ projects: true, routines: true, policies: true, approvalMemory: true, learning: true }, requested);
    const host = document.createElement("div");
    const nav = mountPrimaryNav(host, "rooms", get);
    expect(nav.tagName).toBe("NAV");
    expect(nav.className).toBe("primary-nav");
    expect(nav.getAttribute("aria-label")).toBe("Primary");
    const links = [...nav.querySelectorAll<HTMLAnchorElement>("a")];
    expect(links.map((a) => [a.textContent, a.getAttribute("href")])).toEqual([
      ["Rooms", "/"],
      ["Projects", "/projects"],
      ["Routines", "/routines"],
      ["Policies", "/policies"],
      ["Learning", "/learning"],
    ]);
    expect(links[0].getAttribute("aria-current")).toBe("page");
    expect(links[0].querySelector("svg")?.getAttribute("class")).toBe("icon icon-rooms");
    expect(links[1].querySelector("svg")?.getAttribute("class")).toBe("icon icon-folder");
    expect(links[3].querySelector("svg")?.getAttribute("class")).toBe("icon icon-shield");
    expect(links.map((a) => a.hidden)).toEqual([false, true, true, true, true]);
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(links.every((a) => !a.hidden)).toBe(true);
    expect(requested).toEqual(["/api/install"]);
  });

  it("shows Projects only when the install has the projects capability", async () => {
    const cases: [Record<string, boolean>, boolean][] = [[{ projects: true }, false], [{ projects: false }, true], [{}, true]];
    for (const [caps, hidden] of cases) {
      const nav = mountPrimaryNav(document.createElement("div"), "rooms", installFetch(caps));
      await new Promise((resolve) => setTimeout(resolve, 0));
      const a = nav.querySelector<HTMLAnchorElement>("a.projects-link")!;
      expect([JSON.stringify(caps), a.hidden]).toEqual([JSON.stringify(caps), hidden]);
      expect(a.previousElementSibling?.classList.contains("rooms-link")).toBe(true);
    }
  });

  it("reveals Policies from capabilities regardless of maintainers, hides default-off Learning, and falls back to /policies/approval-memory when only approvalMemory is enabled", async () => {
    const host1 = document.createElement("div");
    const nav1 = mountPrimaryNav(host1, "rooms", installFetch({ routines: false, policies: true, approvalMemory: false, learning: false }));
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(nav1.querySelector<HTMLAnchorElement>("a.routines-link")!.hidden).toBe(true);
    expect(nav1.querySelector<HTMLAnchorElement>("a.policies-link")!.hidden).toBe(false);
    expect(nav1.querySelector<HTMLAnchorElement>("a.policies-link")!.getAttribute("href")).toBe("/policies");
    expect(nav1.querySelector<HTMLAnchorElement>("a.learning-link")!.hidden).toBe(true);

    const host2 = document.createElement("div");
    const nav2 = mountPrimaryNav(host2, "rooms", installFetch({ routines: false, policies: false, approvalMemory: true, learning: false }));
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(nav2.querySelector<HTMLAnchorElement>("a.policies-link")!.hidden).toBe(false);
    expect(nav2.querySelector<HTMLAnchorElement>("a.policies-link")!.getAttribute("href")).toBe("/policies/approval-memory");
  });

  it("shows Learning on its Skills tab when only skills is on, and on /learning when lessons are on", async () => {
    const cases: [Record<string, boolean>, boolean, string][] = [
      [{ learning: false, skills: true }, false, "/learning?tab=skills"],
      [{ learning: true, skills: true }, false, "/learning"],
      [{ learning: true, skills: false }, false, "/learning"],
      [{ learning: false, skills: false }, true, "/learning"],
    ];
    for (const [caps, hidden, href] of cases) {
      const nav = mountPrimaryNav(document.createElement("div"), "rooms", installFetch(caps));
      await new Promise((resolve) => setTimeout(resolve, 0));
      const a = nav.querySelector<HTMLAnchorElement>("a.learning-link")!;
      expect([JSON.stringify(caps), a.hidden, a.getAttribute("href")]).toEqual([JSON.stringify(caps), hidden, href]);
    }
  });

  it("keeps the active section visible immediately even if the install probe fails", async () => {
    const fail = (() => Promise.reject(new Error("offline"))) as typeof fetch;
    for (const [section, sel] of [
      ["projects", "a.projects-link"],
      ["routines", "a.routines-link"],
      ["policies", "a.policies-link"],
      ["learning", "a.learning-link"],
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

  it("leaves all five primary links un-marked when System is active", () => {
    const host = document.createElement("div");
    const nav = mountPrimaryNav(host, "system", installFetch({}));
    expect(nav.querySelector('[aria-current="page"]')).toBeNull();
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

  it("adds a skip link after the page's own, once per target, focusing what it names", () => {
    ensureSkipLink("main");
    const box = document.body.appendChild(Object.assign(document.createElement("textarea"), { id: "box" }));
    const first = ensureSkipTo("box", "Skip to the box", () => box);
    const again = ensureSkipTo("box", "Skip to the box", () => box);
    const links = [...document.body.querySelectorAll<HTMLAnchorElement>("a.skip-link")];
    expect(links.map((a) => a.getAttribute("href"))).toEqual(["#main", "#box"]);
    expect(again).toBe(first);
    first.click();
    expect(document.activeElement).toBe(box);
    for (const a of links) a.remove();
    box.remove();
  });

  it("paints cached optional nav links synchronously on first paint when using browser fetch, then reconciles", async () => {
    sessionStorage.clear();
    sessionStorage.setItem(
      `maku:install-caps:${location.origin}`,
      JSON.stringify({ ts: Date.now(), capabilities: { routines: true, policies: true, approvalMemory: false, learning: true } }),
    );
    let resolveInstall!: (r: Response) => void;
    const origFetch = globalThis.fetch;
    globalThis.fetch = (() => new Promise<Response>((res) => { resolveInstall = res; })) as unknown as typeof fetch;
    try {
      const host = document.createElement("div");
      const nav = mountPrimaryNav(host, "rooms");
      // Synchronously visible before /api/install resolves.
      expect(nav.querySelector<HTMLAnchorElement>("a.routines-link")!.hidden).toBe(false);
      expect(nav.querySelector<HTMLAnchorElement>("a.policies-link")!.hidden).toBe(false);
      expect(nav.querySelector<HTMLAnchorElement>("a.learning-link")!.hidden).toBe(false);
      // Reconciles when live /api/install answers with learning disabled.
      resolveInstall(new Response(JSON.stringify({ unsafe: [], capabilities: { routines: true, policies: false, approvalMemory: true, learning: false } }), { status: 200 }));
      await new Promise((r) => setTimeout(r, 0));
      expect(nav.querySelector<HTMLAnchorElement>("a.routines-link")!.hidden).toBe(false);
      expect(nav.querySelector<HTMLAnchorElement>("a.policies-link")!.hidden).toBe(false);
      expect(nav.querySelector<HTMLAnchorElement>("a.policies-link")!.getAttribute("href")).toBe("/policies/approval-memory");
      expect(nav.querySelector<HTMLAnchorElement>("a.learning-link")!.hidden).toBe(true);
    } finally {
      globalThis.fetch = origFetch;
      sessionStorage.clear();
    }
  });
});

describe("header nav colours", () => {
  it("uses the header's foreground on Policies and System links, never a muted/surface colour", async () => {
    const { readFileSync } = await import("node:fs");
    const { join } = await import("node:path");
    const css = readFileSync(join(__dirname, "../src/app.css"), "utf8");
    const primaryRule = css.match(/\.page-header \.rooms-link[^{]*\{[^}]*\}/)?.[0] ?? "";
    expect(primaryRule).toContain(".policies-link");
    expect(primaryRule).toContain(".projects-link");
    expect(primaryRule).toMatch(/color: var\(--brand-header-foreground\)/);
    expect(primaryRule).not.toMatch(/--muted/);
    const systemRule = css.match(/\.page-header \.system-link \{[^}]*\}/)?.[0] ?? "";
    expect(systemRule).toMatch(/color: var\(--brand-header-foreground\)/);
    expect(systemRule).not.toMatch(/--muted/);
  });
});
