// SPDX-License-Identifier: Apache-2.0

import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { afterEach, describe, expect, it } from "vitest";
import { INTROS } from "../src/intros";
import { mountShell, tabTitle } from "../src/shell";
import { listRooms } from "../src/view";

const theme = { mode: "light" as const, cycle: () => "light" as const };
// A broker that answers GET /api/install with these capabilities, and every other read with [].
const broker = (capabilities: Record<string, boolean>, requested?: string[]) =>
  ((url: string) => {
    requested?.push(String(url));
    return Promise.resolve(new Response(String(url).startsWith("/api/install") ? JSON.stringify({ unsafe: [], capabilities }) : "[]", { status: 200 }));
  }) as unknown as typeof fetch;

afterEach(() => {
  document.querySelector(".skip-link")?.remove();
});

describe("mountShell", () => {
  it("replaces the app's children with the header and an empty main, and returns both", () => {
    const app = document.createElement("div");
    app.append(document.createElement("p"));
    const { header, main } = mountShell(app, { section: "rooms", title: "Rooms", get: broker({}) });
    expect([...app.children].slice(0, 2)).toEqual([header, main]);
    expect(app.children[2].matches("nav.bottom-bar")).toBe(true);
    expect(app.children).toHaveLength(3);
    expect([header.tagName, header.className]).toEqual(["HEADER", "page-header"]);
    expect([main.tagName, main.id, main.className]).toEqual(["MAIN", "main", ""]);
    expect(main.childNodes).toHaveLength(0);
  });

  it("builds the header in order: the brand, the title, then the primary nav, the System link, the hidden bell slot and the theme button", () => {
    const { header } = mountShell(document.createElement("div"), { section: "rooms", title: "Rooms", get: broker({}), theme });
    expect([...header.children].map((c) => c.className)).toEqual(["brand", "page-title", "header-actions"]);
    expect(header.querySelectorAll("h1")).toHaveLength(1);
    expect(header.querySelector("h1")?.textContent).toBe("Rooms");
    const actions = header.querySelector(".header-actions")!;
    expect([...actions.children].map((c) => c.className)).toEqual(["primary-nav", "system-link", "bell", "theme-toggle"]);
    expect(actions.querySelector<HTMLElement>(".bell")?.hidden).toBe(true);
    expect(actions.querySelector("a.system-link")?.getAttribute("href")).toBe("/system");
    expect(actions.querySelector(".theme-toggle")?.textContent).toBe("theme: light");
    expect(header.querySelector("nav.breadcrumb")).toBeNull();
  });

  it("puts the page's one primary act in the title row, right after the title", () => {
    const action = document.createElement("button");
    const { header } = mountShell(document.createElement("div"), { section: "rooms", title: "Rooms", get: broker({}), action });
    expect([...header.children].map((c) => c.className)).toEqual(["brand", "page-title", "page-action", "header-actions"]);
  });

  it("leaves a phone's bottom bar out for a page that says so, and the header then keeps its links", () => {
    const app = document.createElement("div");
    const on = mountShell(app, { section: "rooms", title: "Rooms", get: broker({}) });
    expect([on.header.hasAttribute("data-bar"), !!app.querySelector(".bottom-bar")]).toEqual([true, true]);
    const off = mountShell(app, { section: "rooms", title: "Room", get: broker({}), bottomBar: false });
    expect([off.header.hasAttribute("data-bar"), !!app.querySelector(".bottom-bar")]).toEqual([false, false]);
  });

  it("leaves the theme button out without a theme", () => {
    const { header } = mountShell(document.createElement("div"), { section: "rooms", title: "Rooms", get: broker({}) });
    expect([...header.querySelector(".header-actions")!.children].map((c) => c.className)).toEqual(["primary-nav", "system-link", "bell"]);
  });

  it("marks the current section, visible before the install probe answers, with one probe", () => {
    const requested: string[] = [];
    const { header } = mountShell(document.createElement("div"), { section: "routines", title: "Routines", get: broker({ routines: true }, requested) });
    const current = header.querySelectorAll<HTMLAnchorElement>('nav.primary-nav [aria-current="page"]');
    expect(current).toHaveLength(1);
    expect(current[0].className).toBe("routines-link");
    expect(current[0].hidden).toBe(false);
    expect(header.querySelector("a.system-link")?.getAttribute("aria-current")).toBeNull();
    expect(requested).toEqual(["/api/install"]);
  });

  it("marks the System link, and no primary link, on the system section", () => {
    const { header } = mountShell(document.createElement("div"), { section: "system", title: "System", get: broker({}) });
    expect(header.querySelector('nav.primary-nav [aria-current="page"]')).toBeNull();
    expect(header.querySelector("a.system-link")?.getAttribute("aria-current")).toBe("page");
  });

  it("puts the breadcrumb first in the header, above the title, its last crumb the current page", () => {
    const { header, main } = mountShell(document.createElement("div"), { section: "rooms", title: "Tenant sign-in", get: broker({}),
      crumbs: [{ label: "Rooms", href: "/" }, { label: "Tenant sign-in" }] });
    expect([...header.children].map((c) => c.className)).toEqual(["breadcrumb", "brand", "page-title", "header-actions"]);
    const crumb = header.firstElementChild!;
    expect(crumb.matches('nav.breadcrumb[aria-label="Breadcrumb"]')).toBe(true);
    const link = crumb.querySelector("a")!;
    expect([link.textContent, link.getAttribute("href")]).toEqual(["Rooms", "/"]);
    expect(crumb.querySelector(".breadcrumb-sep")?.getAttribute("aria-hidden")).toBe("true");
    const here = crumb.querySelector('[aria-current="page"]')!;
    expect([here.tagName, here.textContent]).toEqual(["SPAN", "Tenant sign-in"]);
    expect(main.childNodes).toHaveLength(0);
  });

  it("renders no breadcrumb for an empty list of crumbs", () => {
    const { header } = mountShell(document.createElement("div"), { section: "rooms", title: "Rooms", get: broker({}), crumbs: [] });
    expect(header.querySelector("nav.breadcrumb")).toBeNull();
    expect(header.firstElementChild?.className).toBe("brand");
  });

  it("makes sure the page has one skip link to main, however often it mounts", () => {
    mountShell(document.createElement("div"), { section: "rooms", title: "Rooms", get: broker({}) });
    mountShell(document.createElement("div"), { section: "rooms", title: "Rooms", get: broker({}) });
    const links = document.body.querySelectorAll<HTMLAnchorElement>("a.skip-link");
    expect(links).toHaveLength(1);
    expect(document.body.firstElementChild).toBe(links[0]);
    expect(links[0].getAttribute("href")).toBe("#main");
  });

  it("titles the tab with the page, then Maku", () => {
    mountShell(document.createElement("div"), { section: "rooms", title: "Rooms", get: broker({}) });
    expect(document.title).toBe("Rooms · Maku");
    expect(tabTitle("Rooms", 2)).toBe("(2) Rooms · Maku");
  });

  it("puts the section's tabs, then one sentence with its docs link, between the header and main", () => {
    const app = document.createElement("div");
    const tabs = document.createElement("nav");
    const { header, main } = mountShell(app, { section: "routines", title: "Routines", get: broker({}), tabs, intro: INTROS.routines });
    const intro = app.querySelector("p.page-intro")!;
    expect([...app.children].slice(0, 4)).toEqual([header, tabs, intro, main]);
    expect(intro.querySelector("a")?.getAttribute("href")).toBe(INTROS.routines.docs);
  });

  it("gives every page one sentence, and a docs page that exists", () => {
    for (const [page, { text, docs }] of Object.entries(INTROS)) {
      expect(text, page).toMatch(/^[A-Z].*\.$/);
      const path = join(__dirname, "../../website/content/docs", docs.replace("https://maku.build/docs/", ""));
      expect(existsSync(`${path.replace(/\/$/, "")}.md`) || existsSync(join(path, "_index.md")), docs).toBe(true);
    }
  });
});

describe("the shell's breadcrumb in the header", () => {
  it("takes a row of its own across the header's three columns", () => {
    const css = readFileSync(join(__dirname, "../src/app.css"), "utf8");
    const rule = css.match(/\n\.page-header > \.breadcrumb\s*{([^}]*)}/)?.[1] ?? "";
    expect(rule).toMatch(/grid-column:\s*1 \/ -1/);
    expect(rule).toMatch(/margin-bottom:\s*0/);
  });
});

// shape is an element's tree as plain data: its tag, its attributes in order, then its children.
const shape = (el: Element): unknown => [el.tagName, [...el.attributes].map((a) => [a.name, a.value]),
  [...el.childNodes].map((n) => (n instanceof Element ? shape(n) : n.textContent))];

describe("the Rooms list's chrome", () => {
  it("is the shell's: the same header, element for element, beside main#main.rooms-main", async () => {
    const caps = { routines: true, policies: true };
    const listed = document.createElement("div");
    await listRooms(listed, broker(caps), {}, theme, { clock: { now: () => 0, set: () => 0, clear: () => {} } });
    const shelled = document.createElement("div");
    const action = listed.querySelector(".page-action")!.cloneNode(true) as HTMLElement;
    mountShell(shelled, { section: "rooms", title: "Rooms", intro: INTROS.rooms, get: broker(caps), theme, action });
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(listed.children).toHaveLength(4);
    expect(shape(listed.children[1])).toEqual(shape(shelled.children[1]));
    expect(shape(listed.firstElementChild!)).toEqual(shape(shelled.firstElementChild!));
    expect(listed.children[2].matches("main#main.rooms-main")).toBe(true);
  });

  it.each(["view", "projects", "settings", "policy-page", "routines", "routine-catalog", "routine-detail", "routine-editor", "approval-memory"])(
    "%s.ts builds no header of its own", (page) => {
      const src = readFileSync(join(__dirname, `../src/${page}.ts`), "utf8");
      expect(src).not.toMatch(/mountBrand|mountPrimaryNav|mountSystemLink|mountThemeButton|ensureSkipLink|document\.title = [`"]|"page-header"/);
    });
});
