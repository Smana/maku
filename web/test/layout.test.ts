// SPDX-License-Identifier: Apache-2.0
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { trackPinned } from "../src/pinned";

// jsdom lays nothing out: the rules that keep every page usable from 320 px up are pinned here as
// text, and were measured in a browser at 320, 390, 720x450, 768, 1024, 1280 and 1440 px.
const css = readFileSync(join(__dirname, "../src/app.css"), "utf8");
const media = (query: string) => {
  const esc = query.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  const blocks = [...css.matchAll(new RegExp(`@media ${esc}\\s*{([\\s\\S]*?)\\n}\\n`, "g"))].map((m) => m[1]);
  expect(blocks, `@media ${query}`).not.toHaveLength(0);
  return blocks.join("\n");
};
const decl = (src: string, sel: string) => {
  const esc = sel.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  const m = src.match(new RegExp(`(?:^|\\n)\\s*${esc}\\s*{([^}]*)}`));
  expect(m, `rule ${sel}`).not.toBeNull();
  return m![1];
};

describe("the header leaves room for the page", () => {
  const narrow = () => media("(max-width: 959.98px)");
  it("gives the title at least 200 px beside the navigation", () => {
    expect(decl(css, ".page-header")).toMatch(/grid-template-columns:\s*auto minmax\(200px, 1fr\) auto/);
  });
  it("under 960 px puts the navigation on its own row and scrolls away", () => {
    expect(decl(narrow(), ".page-header")).toMatch(/position:\s*static;\s*grid-template-columns:\s*auto minmax\(0, 1fr\)/);
    expect(decl(narrow(), ".page-header > .header-actions")).toMatch(/grid-column:\s*1 \/ -1;\s*justify-content:\s*flex-start/);
  });
  it("on the narrowest phones gives the title a row too", () => {
    expect(decl(media("(max-width: 380px)"), ".page-header > .page-title")).toMatch(/grid-column:\s*1 \/ -1/);
  });
  it("in a room under 960 px keeps the title beside the lockup and gives the band the whole width", () => {
    const room = media("(min-width: 641px) and (max-width: 959.98px)");
    expect(decl(room, ".page-header > .strip")).toMatch(/grid-column:\s*1 \/ -1/);
    expect(decl(room, ".page-header > .strip > .strip-head")).toMatch(/grid-column:\s*2;/);
  });
  it("under 600 px of height pins nothing", () => {
    expect(decl(media("(max-height: 599.98px)"), ".page-header, .page-dock, .banner-unsandboxed")).toMatch(/position:\s*static/);
  });
});

describe("a focused or linked element clears what is pinned", () => {
  it("pads the root's scroll by the header and the dock", () => {
    expect(css).toMatch(/:root \{ scroll-padding-block:\s*calc\(var\(--header-h, 72px\) \+ 8px\) calc\(var\(--dock-h, 0px\) \+ 8px\)/);
  });
  it("adds neither height a second time as a margin", () => {
    expect(css).not.toMatch(/scroll-margin[^;}]*--(header|dock)-h/);
  });
});

describe("trackPinned", () => {
  let fire: () => void;
  beforeEach(() => vi.stubGlobal("ResizeObserver", class {
    constructor(cb: () => void) { fire = cb; }
    observe() {}
    disconnect() {}
  }));
  afterEach(() => { vi.unstubAllGlobals(); document.documentElement.removeAttribute("style"); document.body.replaceChildren(); });
  const part = (height: number, position: string) => {
    const e = document.createElement("div");
    e.style.position = position;
    Object.defineProperty(e, "offsetHeight", { value: height, configurable: true });
    document.body.append(e);
    return e;
  };
  const read = (name: string) => document.documentElement.style.getPropertyValue(name);

  it("publishes what is pinned: the banner with the header above, the dock below", () => {
    trackPinned({ banner: part(30, "sticky"), header: part(72, "sticky"), dock: part(200, "sticky") });
    expect([read("--banner-h"), read("--header-h"), read("--dock-h")]).toEqual(["30px", "102px", "200px"]);
  });
  it("counts nothing for a part that scrolls away or is hidden", () => {
    const banner = part(30, "sticky");
    banner.hidden = true;
    trackPinned({ banner, header: part(232, "static"), dock: part(200, "static") });
    expect([read("--banner-h"), read("--header-h"), read("--dock-h")]).toEqual(["0px", "0px", "0px"]);
  });
  it("reads again when a part or the window changes", () => {
    const header = part(72, "sticky");
    const stop = trackPinned({ header });
    header.style.position = "static";
    window.dispatchEvent(new Event("resize")); // a height change alone resizes no part
    expect(read("--header-h")).toBe("0px");
    header.style.position = "sticky";
    fire();
    expect(read("--header-h")).toBe("72px");
    stop();
    header.style.position = "static";
    window.dispatchEvent(new Event("resize"));
    expect(read("--header-h")).toBe("72px");
  });
  it("a second page's parts replace the first's", () => {
    const first = part(72, "sticky");
    trackPinned({ header: first });
    trackPinned({ header: part(50, "sticky") });
    first.style.position = "static";
    window.dispatchEvent(new Event("resize"));
    expect(read("--header-h")).toBe("50px");
  });
});
