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
  it("keeps the page's one act in the title row at every width", () => {
    expect(decl(css, ".page-header:has(> .page-action)")).toMatch(/auto minmax\(min-content, 1fr\) auto auto/);
    expect(decl(narrow(), ".page-header:has(> .page-action)")).toMatch(/auto minmax\(0, 1fr\) auto/);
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

describe("a phone's bars", () => {
  const phone = () => media("(max-width: 640px)");
  it("keeps the top bar to the mark, the title and the page's act, and only where the bottom bar has the links", () => {
    expect(decl(phone(), ".page-header[data-bar]")).toMatch(/min-height:\s*56px/);
    expect(decl(phone(), ".page-header[data-bar] > .header-actions, .page-header[data-bar] .brand-wordmark")).toMatch(/display:\s*none/);
    expect(decl(css, ".bottom-bar, .room-back")).toMatch(/display:\s*none/); // above a phone
  });
  it("gives a room its way back in the top bar in place of the links", () => {
    expect(decl(phone(), ".page-header:has(> .room-back) :is(.header-actions, .brand-wordmark)")).toMatch(/display:\s*none/);
    expect(decl(phone(), ".page-header:has(> .room-back)")).toMatch(/env\(safe-area-inset-top\)/);
    expect(decl(phone(), ".page-header > .room-back")).toMatch(/min-height:\s*var\(--hit\)/);
  });
  it("puts what waits right after the status in a room: the agent's last words step aside", () => {
    expect(decl(phone(), ".strip-band[data-needs] .strip-now")).toMatch(/display:\s*none/);
  });
  it("clears the screen's own edges, and ends the page above the bottom bar", () => {
    expect(readFileSync(join(__dirname, "../src/index.html"), "utf8")).toContain("viewport-fit=cover");
    expect(decl(phone(), ".page-header[data-bar]")).toMatch(/env\(safe-area-inset-top\)/);
    expect(decl(phone(), ".bottom-bar")).toMatch(/env\(safe-area-inset-right\) env\(safe-area-inset-bottom\) env\(safe-area-inset-left\)/);
    expect(decl(phone(), "#app:has(> .bottom-bar)")).toMatch(/padding-bottom:\s*calc\(56px \+ env\(safe-area-inset-bottom\)\)/);
  });
});

describe("every column can be reached", () => {
  it("shows a room's row whole at every width: two lines that wrap, no column to lose", () => {
    expect(decl(css, ".room-items .room-row")).toMatch(/grid-template-columns:\s*minmax\(0, 1fr\) auto/);
    expect(decl(css, ".room-items .room-meta")).toMatch(/flex-wrap:\s*wrap/);
    expect(css).not.toMatch(/\.room-items[^{]*{[^}]*display:\s*none/);
  });
  it("stacks a project's row on a phone and hides none of its cells", () => {
    const phone = media("(max-width: 600px)");
    expect(decl(phone, ".project-table tr")).toMatch(/display:\s*flex;\s*flex-wrap:\s*wrap/);
    expect(phone).not.toMatch(/\.project-index td[^{]*{\s*display:\s*none/);
  });
  it("keeps a project's cards as wide as the page allows, and each one's link inside its card", () => {
    expect(decl(css, ".project-cards")).toMatch(/grid-template-columns:\s*repeat\(auto-fill, minmax\(min\(100%, 20rem\), 1fr\)\)/);
    expect(decl(css, ":is(.project-card, .project-finished)")).toMatch(/position:\s*relative/);
    expect(decl(css, ".project :is(.project-need p, .project-ref, .project-title, .row-status-words, .project-how)")).toMatch(/overflow-wrap:\s*anywhere/);
  });
  it("wraps a repository's name and a table's words instead of pushing columns out", () => {
    expect(decl(css, ".rooms td.repo")).toMatch(/overflow-wrap:\s*anywhere/);
    expect(decl(css, ".project-index .project-issue")).toMatch(/overflow-wrap:\s*anywhere/);
    expect(decl(css, ".project-index .project-issue")).not.toMatch(/nowrap/);
    expect(decl(css, ".settings .settings-table td")).toMatch(/overflow-wrap:\s*anywhere/);
  });
  it("keeps a select inside its row, whatever its longest option", () => {
    expect(decl(css, "select")).toMatch(/max-width:\s*100%/);
    expect(decl(css, "label:has(> select)")).toMatch(/max-width:\s*100%/);
  });
});

describe("nothing moves while a page loads", () => {
  it("gives the Rooms toolbar's repository select one width", () => {
    expect(decl(css, '.list-tools select[name="repo"]')).toMatch(/width:\s*13em/);
  });
  it("keeps the navigation's place until the install answers", () => {
    expect(decl(css, ".primary-nav[data-pending] > a[hidden]")).toMatch(/visibility:\s*hidden/);
  });
  it("draws a loading room's header at its usual height and the grey shapes alone under it", () => {
    expect(decl(css, "[data-loading] .strip-band")).toMatch(/min-height:\s*144px/);
    expect(decl(css, "[data-loading] > .room-body > :not(.skeleton)")).toMatch(/display:\s*none/);
  });
});

describe("a stacked repository row", () => {
  it("leaves its cells the grid's width: a 1 % column belongs to the wide table alone", () => {
    expect(css).toMatch(/@media \(min-width: 720\.02px\) \{[^@]*\.repo-table[^@]*width: 1%/);
    expect(css.match(/\.repo-table[^{}]*\{ width: 1%/g)).toHaveLength(1);
  });
});

describe("a badge in a table", () => {
  it("is never broken inside its word", () => {
    expect(decl(css, ".settings .settings-table .mode-badge")).toMatch(/white-space:\s*nowrap/);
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
    trackPinned({ header: part(72, "sticky"), dock: part(56, "fixed") }); // a phone's bottom bar
    expect(read("--dock-h")).toBe("56px");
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

describe("the Policies index's status filter", () => {
  it("marks the choice that is on by a check and its weight, not by a tone alone", () => {
    expect(decl(css, '.evidence-status-filter button[aria-pressed="true"]')).toMatch(/font-weight:\s*700/);
    expect(decl(css, '.evidence-status-filter button[aria-pressed="true"]::before')).toMatch(/border-width:\s*0 0 1\.5px 1\.5px/);
  });
});
