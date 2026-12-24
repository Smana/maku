import { describe, expect, it } from "vitest";
import { modeBadge, statePill, toneOf } from "../src/badges";

describe("statePill", () => {
  it.each([["passed", "Passed"], ["half_open", "Half open"], ["Would merge (shadow)", "Would merge (shadow)"]])("reads %s as %s", (text, words) =>
    expect(statePill(text, "ok").textContent).toBe(words));
  it("carries its tone, and sets a hostile word as text", () => {
    const p = statePill("<img src=x>", "bad", "why");
    expect([p.dataset.tone, p.title, p.querySelector("img")]).toEqual(["bad", "why", null]);
  });
});

describe("modeBadge", () => {
  it.each([["live", "Live"], ["shadow", "Shadow"], ["off", "Off"], ["propose", "Propose"], ["draft", "Draft PR"], ["pr", "Pull request"],
    ["disabled", "Disabled"], ["brand_new", "Brand new"], ["constructor", "Constructor"]])("reads %s as %s", (mode, words) => {
    const b = modeBadge(mode);
    expect([b.textContent, b.dataset.mode]).toEqual([words, mode]);
    expect(b.title).not.toBe("");
  });
});

it("gives a state word one tone, and an unknown one none", () =>
  expect(["active", "Suspended", "failed", "constructor"].map(toneOf)).toEqual(["ok", "warn", "bad", "muted"]));
