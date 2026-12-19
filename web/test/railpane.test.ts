// SPDX-License-Identifier: Apache-2.0
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { mountRailPane } from "../src/railpane";
import type { Flow, FlowNode } from "../src/summary";

const node = (persona: string, o: Partial<FlowNode> = {}): FlowNode =>
  ({ run: persona, persona, role: persona, round: 1, fromSeq: 1, toSeq: 2, tools: { ok: 0, failed: 0 }, ...o });
const flow: Flow = {
  nodes: [node("scoper", { endedAt: "2026-01-01T00:00:00Z", outcome: "succeeded" }), node("tester", { endedAt: "2026-01-01T00:00:00Z", outcome: "succeeded" }), node("implementer")],
  ghosts: ["reviewer"],
};
const mount = (f: Flow) => {
  const pane = mountRailPane({ select: () => {} });
  document.body.append(pane.body);
  pane.show(f, "running", Date.now());
  return { pane, dots: pane.body.querySelector<HTMLButtonElement>(".rail-dots")! };
};

describe("the narrow strip", () => {
  it("reads as a labelled path", () => {
    expect(mount(flow).dots.textContent).toBe("scoper\u00a0✓ · tester\u00a0✓ · implementer\u00a0● · reviewer\u00a0○");
  });
  it("keeps each name with its glyph by a no-break space, so items wrap whole and a long name still wraps", () => {
    const { dots } = mount({ nodes: [node("implementer")] });
    expect(dots.querySelector(".rail-dot")!.textContent).toBe("implementer\u00a0●");
  });
  it("names every step in words, starting with the visible ones (label in name)", () => {
    expect(mount(flow).dots.getAttribute("aria-label")).toBe(
      "scoper done, tester done, implementer running, reviewer planned: show the task path");
  });
  it("shows the rail, and below 1100 px its drawer, for a run setup with no path", () => {
    const pane = mountRailPane({ select: () => {} });
    document.body.append(pane.body);
    const dots = pane.body.querySelector<HTMLButtonElement>(".rail-dots")!;
    pane.show(undefined, "Active", Date.now());
    expect([pane.body.classList.contains("has-rail"), pane.rail.el.hidden, dots.hidden]).toEqual([false, true, true]);
    const setup = document.createElement("div");
    pane.rail.extras.append(setup);
    pane.sync();
    expect([pane.body.classList.contains("has-rail"), pane.rail.el.hidden, dots.hidden]).toEqual([true, false, false]);
    expect([dots.textContent, dots.getAttribute("aria-label")]).toEqual(["Run setup", "Show the run setup"]);
    setup.hidden = true;
    pane.sync();
    expect([pane.body.classList.contains("has-rail"), pane.rail.el.hidden]).toEqual([false, true]);
  });
  it("gives a failed run the rail's ✗ and its word", () => {
    const { dots } = mount({ nodes: [node("implementer", { endedAt: "x", outcome: "failed" })] });
    expect(dots.textContent).toBe("implementer\u00a0✗");
    expect(dots.getAttribute("aria-label")).toContain("implementer failed");
    expect(dots.querySelector<HTMLElement>(".rail-dot")?.dataset.state).toBe("failed");
    expect(dots.querySelector<HTMLElement>(".rail-dot-glyph")?.dataset.state).toBe("failed");
  });
  it("attaches state data attributes on each glyph and includes a chevron affordance", () => {
    const { dots } = mount(flow);
    const states = [...dots.querySelectorAll<HTMLElement>(".rail-dot-glyph")].map((g) => g.dataset.state);
    expect(states).toEqual(["done", "done", "live", "ghost"]);
    expect(dots.querySelector("svg.icon-chevron")).not.toBeNull();
  });
  it("opens the drawer as an accessible modal dialog with backdrop, focus trap, Escape and focus return", () => {
    const { pane, dots } = mount(flow);
    const backdrop = pane.body.querySelector<HTMLElement>(".rail-backdrop")!;
    expect(backdrop.hidden).toBe(true);
    expect(dots.getAttribute("aria-controls")).toBe(pane.rail.el.id);
    expect(dots.getAttribute("aria-expanded")).toBe("false");
    expect(pane.rail.el.getAttribute("role")).toBeNull();
    dots.click();
    expect(pane.rail.el.classList.contains("open")).toBe(true);
    expect(backdrop.hidden).toBe(false);
    expect(dots.getAttribute("aria-expanded")).toBe("true");
    expect(pane.rail.el.getAttribute("role")).toBe("dialog");
    expect(pane.rail.el.getAttribute("aria-modal")).toBe("true");
    expect(pane.rail.el.getAttribute("aria-label")).toBe("Run progress");
    const closeBtn = pane.body.querySelector<HTMLButtonElement>(".rail-close")!;
    expect(document.activeElement).toBe(closeBtn);

    // Shift+Tab from first focusable wraps to the last focusable button in the drawer.
    const enabled = [...pane.rail.el.querySelectorAll<HTMLButtonElement>("button:not([disabled])")];
    expect(enabled.length).toBeGreaterThan(1);
    pane.rail.el.dispatchEvent(new KeyboardEvent("keydown", { key: "Tab", shiftKey: true, cancelable: true }));
    expect(document.activeElement).toBe(enabled[enabled.length - 1]);
    // Tab from last focusable wraps back to the Close button.
    pane.rail.el.dispatchEvent(new KeyboardEvent("keydown", { key: "Tab", cancelable: true }));
    expect(document.activeElement).toBe(closeBtn);

    // Clicking backdrop closes the drawer and restores focus to the toggle button.
    backdrop.click();
    expect(pane.rail.el.classList.contains("open")).toBe(false);
    expect(backdrop.hidden).toBe(true);
    expect(dots.getAttribute("aria-expanded")).toBe("false");
    expect(pane.rail.el.getAttribute("role")).toBeNull();
    expect(pane.rail.el.getAttribute("aria-modal")).toBeNull();
    expect(document.activeElement).toBe(dots);

    // Close button also closes and restores focus.
    dots.click();
    closeBtn.click();
    expect(dots.getAttribute("aria-expanded")).toBe("false");
    expect(document.activeElement).toBe(dots);
  });
});

describe("the pane", () => {
  it("hands the viewer to the rail, so the viewer's steers read you", () => {
    const pane = mountRailPane({ select: () => {}, you: () => "human:ana" });
    document.body.replaceChildren(pane.body);
    pane.rail.live({ v: 1, id: "e", seq: 3, roomId: "r", actor: { kind: "human", id: "human:ana" }, type: "message", origin: "humanapi",
      ts: new Date().toISOString(), redactions: [], payload: { kind: "chat", text: "x", delivery: "steering" } });
    pane.show({ nodes: [node("implementer", { fromSeq: 1, toSeq: 0, steered: 1 })] }, "Implementing", Date.now());
    pane.body.querySelector<HTMLButtonElement>("li.rail-node button")!.focus();
    expect(pane.body.querySelector(".rail-steers > li")!.textContent).toMatch(/^you, /);
  });
});

describe("the strip's stylesheet", () => {
  const css = readFileSync(join(__dirname, "../src/app.css"), "utf8");
  const body = (sel: string) => css.match(new RegExp(`\\n${sel.replace(/[.]/g, "\\.")}\\s*{([^}]*)}`))![1];
  it("wraps within the window, on the type scale", () => {
    expect(css).not.toMatch(/\.rail-dot[^{]*{[^}]*white-space:\s*nowrap/);
    expect(body(".rail-dots")).toMatch(/overflow-wrap:\s*anywhere/);
    expect(body(".rail-dots")).toMatch(/font-size:\s*var\(--text-small\)/);
  });
});

// [ and ] (shortcuts.ts): the focus walks the path's runs, without switching to a run's view. From
// outside the rail the first press lands where the reader is: the run the transcript is at, else
// the live one.
describe("stepping through the runs", () => {
  const focused = () => (document.activeElement as HTMLElement | null)?.closest<HTMLElement>("li.rail-node")?.dataset.run;
  it("lands on the live run first, then walks either way and stops at the ends", () => {
    document.body.replaceChildren();
    const { pane } = mount({ nodes: flow.nodes });
    pane.step(1);
    expect(focused()).toBe("implementer");
    pane.step(-1);
    expect(focused()).toBe("tester");
    pane.step(-1);
    pane.step(-1);
    expect(focused()).toBe("scoper");
    pane.step(1);
    pane.step(1);
    pane.step(1);
    expect(focused()).toBe("implementer");
  });
  it("lands on the run the transcript is at, when one is marked", () => {
    document.body.replaceChildren();
    const { pane } = mount({ nodes: flow.nodes });
    pane.rail.mark("tester");
    pane.step(-1);
    expect(focused()).toBe("tester");
  });
  it("selects nothing: the focus moves, the view stays", () => {
    document.body.replaceChildren();
    const picked: (string | undefined)[] = [];
    const pane = mountRailPane({ select: (r) => picked.push(r) });
    document.body.append(pane.body);
    pane.show({ nodes: flow.nodes }, "running", Date.now());
    pane.step(1);
    pane.step(1);
    expect(picked).toEqual([]);
  });
  it("does nothing with no path", () => {
    document.body.replaceChildren();
    const pane = mountRailPane({ select: () => {} });
    document.body.append(pane.body);
    pane.show(undefined, "Active", Date.now());
    expect(pane.step(1)).toBe(false);
  });
  it("opens the drawer first below 1100 px", () => {
    document.body.replaceChildren();
    const was = globalThis.matchMedia;
    globalThis.matchMedia = ((q: string) => ({ matches: q.includes("max-width"), media: q })) as unknown as typeof matchMedia;
    try {
      const { pane } = mount({ nodes: flow.nodes });
      pane.step(1);
      expect(pane.rail.el.classList.contains("open")).toBe(true);
      expect(focused()).toBe("implementer");
    } finally {
      globalThis.matchMedia = was;
    }
  });
  it("stays on the Team tab when stepping on a room with no runs", () => {
    document.body.replaceChildren();
    const teamEl = document.createElement("section");
    const pane = mountRailPane({ select: () => {}, team: { el: teamEl } });
    document.body.append(pane.body);
    pane.show(undefined, "Active", Date.now());
    pane.openTeam();
    expect(pane.activeTab()).toBe("team");
    expect(pane.step(1)).toBe(false);
    expect(pane.activeTab()).toBe("team");
  });
});

describe("narrow-screen Team drawer interactions", () => {
  const withNarrow = (fn: () => void) => {
    const was = globalThis.matchMedia;
    globalThis.matchMedia = ((q: string) => ({ matches: q.includes("max-width"), media: q })) as unknown as typeof matchMedia;
    try { fn(); } finally { globalThis.matchMedia = was; }
  };

  it("tracks isTeamVisible, shows unread cue on mobile .rail-dots when closed on Team, and calls onOpen on reopen", () => {
    document.body.replaceChildren();
    withNarrow(() => {
      const teamEl = document.createElement("section");
      let opened = 0;
      const pane = mountRailPane({ select: () => {}, team: { el: teamEl, onOpen: () => { opened++; } } });
      document.body.append(pane.body);
      pane.show(flow, "running", Date.now());
      const dots = pane.body.querySelector<HTMLButtonElement>(".rail-dots")!;

      // Open drawer, switch to Team, then close drawer.
      dots.click();
      expect(pane.isTeamVisible()).toBe(false);
      pane.rail.el.querySelector<HTMLButtonElement>('.rail-tab[data-tab="team"]')!.click();
      expect(pane.isTeamVisible()).toBe(true);
      expect(opened).toBe(1);

      pane.closeDrawer();
      expect(pane.rail.el.classList.contains("open")).toBe(false);
      expect(pane.activeTab()).toBe("team");
      expect(pane.isTeamVisible()).toBe(false);

      // A Team comment arriving while drawer is closed on Team marks unread on both tab and .rail-dots.
      pane.markTeamUnread();
      expect(pane.rail.el.querySelector<HTMLElement>(".rail-tab-unread")!.hidden).toBe(false);
      expect(dots.querySelector(".rail-dots-unread")).not.toBeNull();
      expect(dots.getAttribute("aria-label")).toContain("unread Team messages");

      // Reopening the drawer directly onto Team clears unread and fires onOpen once.
      dots.click();
      expect(pane.isTeamVisible()).toBe(true);
      expect(pane.rail.el.querySelector<HTMLElement>(".rail-tab-unread")!.hidden).toBe(true);
      expect(dots.querySelector(".rail-dots-unread")).toBeNull();
      expect(opened).toBe(2);

      // Programmatic openTeam on mobile when closed fires onOpen once, not twice.
      pane.closeDrawer();
      pane.openTeam();
      expect(pane.rail.el.classList.contains("open")).toBe(true);
      expect(opened).toBe(3);
    });
  });

  it("ignores Escape on the drawer when a child already prevented default", () => {
    document.body.replaceChildren();
    withNarrow(() => {
      const teamEl = document.createElement("section");
      const child = document.createElement("textarea");
      child.addEventListener("keydown", (e) => { if (e.key === "Escape") e.preventDefault(); });
      teamEl.append(child);
      const pane = mountRailPane({ select: () => {}, team: { el: teamEl } });
      document.body.append(pane.body);
      pane.sync();
      pane.openTeam();
      expect(pane.rail.el.classList.contains("open")).toBe(true);

      child.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true }));
      expect(pane.rail.el.classList.contains("open")).toBe(true);

      // Unhandled Escape still closes the drawer.
      pane.rail.el.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true }));
      expect(pane.rail.el.classList.contains("open")).toBe(false);
    });
  });
});
