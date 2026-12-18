import { describe, expect, it } from "vitest";
import { pulse, QUIET_AFTER_MS } from "../src/liveness";

// Motion is evidence of life: the page moves only while the socket is live, an agent runs and the
// log moved within QUIET_AFTER_MS. Otherwise it goes still, and a quiet run says for how long.
describe("pulse", () => {
  const now = Date.parse("2026-12-18T10:00:00Z");
  const ago = (ms: number) => now - ms;
  it.each([
    ["a live socket, a running agent, a fresh event", { live: true, running: true, lastEventAt: ago(5_000) }, { on: true }],
    ["an event just under the threshold", { live: true, running: true, lastEventAt: ago(QUIET_AFTER_MS - 1) }, { on: true }],
    ["an event at the threshold: quiet", { live: true, running: true, lastEventAt: ago(QUIET_AFTER_MS) }, { on: false, quietMs: QUIET_AFTER_MS }],
    ["a run quiet for 7 min", { live: true, running: true, lastEventAt: ago(7 * 60_000) }, { on: false, quietMs: 7 * 60_000 }],
    ["a socket that is not live", { live: false, running: true, lastEventAt: ago(5_000) }, { on: false }],
    ["no agent running", { live: true, running: false, lastEventAt: ago(5_000) }, { on: false }],
    ["no event seen yet", { live: true, running: true, lastEventAt: undefined }, { on: false }],
    ["an event stamped ahead of the clock (skew)", { live: true, running: true, lastEventAt: now + 3_000 }, { on: true }],
  ])("%s", (_, input, want) => {
    expect(pulse({ ...input, now })).toEqual(want);
  });
  it("waits two minutes before calling a run quiet", () => {
    expect(QUIET_AFTER_MS).toBe(2 * 60_000);
  });
});
