import { describe, expect, it } from "vitest";
import { icon, statusIcon } from "../src/icons";

describe("icon", () => {
  it("draws an outline glyph in currentColor on a 16 px grid", () => {
    const svg = icon("check");
    expect(svg.namespaceURI).toBe("http://www.w3.org/2000/svg");
    expect(svg.getAttribute("viewBox")).toBe("0 0 16 16");
    expect([svg.getAttribute("fill"), svg.getAttribute("stroke"), svg.getAttribute("stroke-width")]).toEqual(["none", "currentColor", "1.5"]);
    expect(svg.getAttribute("class")).toBe("icon icon-check");
    expect(svg.querySelectorAll("path").length).toBeGreaterThan(0);
  });
  it("hides a decorative glyph from assistive tech", () => {
    expect(icon("send").getAttribute("aria-hidden")).toBe("true");
    expect(icon("send").getAttribute("role")).toBeNull();
  });
  it("names a glyph that is the only sign of a state", () => {
    const svg = icon("spinner", "running");
    expect([svg.getAttribute("role"), svg.getAttribute("aria-label"), svg.getAttribute("aria-hidden")]).toEqual(["img", "running", null]);
  });
  it("carries no attribute the CSP or the inert check refuses", () => {
    for (const n of [icon("ban"), ...icon("ban").querySelectorAll("*")]) {
      for (const a of n.attributes) expect(a.name === "style" || a.name.startsWith("on"), a.name).toBe(false);
    }
  });
  it("provides gear, shield, rooms, play, pause, hourglass and tag on the same 16×16 1.5 px outline grid", () => {
    for (const name of ["gear", "shield", "rooms", "folder", "play", "pause", "hourglass", "tag"] as const) {
      const svg = icon(name);
      expect(svg.getAttribute("viewBox")).toBe("0 0 16 16");
      expect([svg.getAttribute("fill"), svg.getAttribute("stroke"), svg.getAttribute("stroke-width")]).toEqual(["none", "currentColor", "1.5"]);
      expect(svg.getAttribute("class")).toBe(`icon icon-${name}`);
      expect(svg.querySelectorAll("path").length).toBeGreaterThan(0);
    }
  });
});

describe("statusIcon", () => {
  it("draws one glyph per run-status kind, decorative, and none for an unknown kind", () => {
    const want: Record<string, string> = {
      running: "dot", queued: "circle", "waiting-you": "clock", "waiting-other": "clock", "waiting-pr": "clock",
      waiting: "clock", finished: "check", done: "check", failed: "x", stopped: "square", "not-started": "circle",
    };
    for (const [kind, name] of Object.entries(want)) {
      const svg = statusIcon(kind)!;
      expect(svg.getAttribute("class")).toBe(`icon icon-${name}`);
      expect(svg.getAttribute("aria-hidden")).toBe("true");
    }
    expect(statusIcon("")).toBeNull();
    expect(statusIcon("nope")).toBeNull();
  });
});
