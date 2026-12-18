// SPDX-License-Identifier: Apache-2.0

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ANNOUNCE_GAP_MS, mountAnnouncer, spoken } from "../src/announce";
import type { RoomEvent } from "../src/conn";

const implementer = { kind: "agent", id: "agent:ikely2yk", role: "implementer" };
const ev = (seq: number, type: string, payload: Record<string, unknown>, actor: RoomEvent["actor"] = implementer): RoomEvent => ({
  v: 1, id: `id${seq}`, seq, roomId: "3kq7x2ma", runId: "ikely2yk", actor, type, origin: "harness",
  ts: "2026-12-18T10:00:00Z", redactions: [], payload,
});
const say = (text: string, actor?: RoomEvent["actor"], extra: Record<string, unknown> = {}) =>
  ev(1, "message", { kind: "chat", text, delivery: "none", ...extra }, actor);

// What the transcript's live region says: new agent prose and other people's messages, never a tool
// row, the room's plumbing or the boilerplate, and never the viewer's own message.
describe("spoken", () => {
  it.each([
    ["an agent's prose", say("Reading the **plugin** SDK types."), "implementer: Reading the plugin SDK types."],
    ["a human's message", say("Please keep the old flag.", { kind: "human", id: "human:alice" }), "alice: Please keep the old flag."],
    ["the viewer's own message", say("ship it", { kind: "human", id: "human:me" }), ""],
    ["a tool call", ev(2, "tool_call", { callId: "a", tool: "terminal", args: { command: "ls" } }), ""],
    ["a tool result", ev(3, "tool_result", { callId: "a", status: "ok", output: "x" }), ""],
    ["a state change", ev(4, "state_changed", { kind: "run_phase", phase: "Running" }), ""],
    ["the harness's start note", say("Harness (implementer): the agent started working.", implementer, { kind: "progress" }), ""],
    ["the skills pin", say("Skills offered to implementer: a, b", { kind: "system", id: "system:room-broker" }, { kind: "skills_pinned" }), ""],
    ["a system actor's line", say("Task snapshot", { kind: "system", id: "system:factory" }), ""],
    ["an empty message", say("   "), ""],
    ["a run's long brief", say(`You are the implementer.\n${"x".repeat(500)}`, implementer, { to: ["agent:ikely2yk"] }), ""],
  ])("%s", (_, e, want) => expect(spoken(e, "human:me")).toBe(want));

  it("trims a long message to its start", () => {
    const s = spoken(say(`${"word ".repeat(80)}end`), "human:me");
    expect(s.length).toBeLessThanOrEqual(160 + "implementer: ".length);
    expect(s.endsWith("…")).toBe(true);
  });
});

describe("the transcript's announcer", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it("is a polite, atomic region, hidden from the eye", () => {
    const a = mountAnnouncer();
    expect(a.el.getAttribute("aria-live")).toBe("polite");
    expect(a.el.getAttribute("aria-atomic")).toBe("true");
    expect(a.el.classList.contains("sr-only")).toBe(true);
  });

  it("says the first message at once, then at most one every gap, the latest one", () => {
    const a = mountAnnouncer();
    a.offer(say("First."), "human:me");
    expect(a.el.textContent).toBe("implementer: First.");
    a.offer(say("Second."), "human:me");
    a.offer(ev(9, "tool_call", { callId: "b", tool: "terminal", args: {} }), "human:me");
    a.offer(say("Third."), "human:me");
    expect(a.el.textContent).toBe("implementer: First.");
    vi.advanceTimersByTime(ANNOUNCE_GAP_MS - 1);
    expect(a.el.textContent).toBe("implementer: First.");
    vi.advanceTimersByTime(1);
    expect(a.el.textContent).toBe("implementer: Third.");
    // Quiet after it: nothing is said again.
    vi.advanceTimersByTime(10 * ANNOUNCE_GAP_MS);
    expect(a.el.textContent).toBe("implementer: Third.");
    a.offer(say("Fourth."), "human:me");
    expect(a.el.textContent).toBe("implementer: Fourth.");
  });

  it("ignores what it would not say, and stops with the page", () => {
    const a = mountAnnouncer();
    a.offer(ev(2, "tool_result", { callId: "a", status: "ok" }), "human:me");
    expect(a.el.textContent).toBe("");
    a.offer(say("One."), "human:me");
    a.offer(say("Two."), "human:me");
    a.dispose();
    vi.advanceTimersByTime(ANNOUNCE_GAP_MS);
    expect(a.el.textContent).toBe("implementer: One.");
  });
});
