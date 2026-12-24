// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from "vitest";
import { blockerLine } from "../src/promote-blockers";

describe("why Promote is disabled (correctness signals W6)", () => {
  const e = { clean: 7, minimum: 20, bad: 2 };
  it("says each blocker of the table with its next step", () => {
    expect(blockerLine("below_minimum", e)).toEqual({ code: "below_minimum", says: "Needs 13 more decisions you agree with.", next: "Merge unchanged the pull requests it would have merged." });
    expect(blockerLine("bad_outcome", e).says).toBe("2 wrong calls among its recent merges.");
    expect(blockerLine("no_drill", e).next).toContain("maku policy drill");
    expect(blockerLine("history_unread", { ...e, unread: [9, 12] })).toEqual({ code: "history_unread",
      says: "Maku cannot read who changed #9, #12, or what it said when it merged: it may hide a wrong call.",
      next: expect.stringContaining("If Maku's question on it is gone, it blocks until 180 days after its merge, unless you label it `factory/wrong`.") });
    expect(blockerLine("drill_not_passed", e).says).toBe("No rollback drill on this repository yet.");
  });
  it("names the second plan's blockers only under the rules that emit them", () => {
    expect(blockerLine("Unchecked", e)).toEqual({ code: "Unchecked", says: "Something this page does not know (Unchecked).", unknown: true });
    expect(blockerLine("Unchecked", e, { uncheckedStaysShadow: true }).says).toBe("Nothing checks what these changes mean, so this policy cannot merge alone.");
    expect(blockerLine("candidates_open", e, { wrongLabel: true }).says).toContain("Answer them first.");
    expect(blockerLine("x_y", e)).toEqual({ code: "x_y", says: "Something this page does not know (x_y).", unknown: true });
  });
  it("says why the factory would refuse the binding live, in the factory's words", () => {
    const why = "class x: add proof to MergePolicy x, or set mode: shadow";
    expect(blockerLine("live_refused", { ...e, refusal: why })).toEqual({ code: "live_refused", says: `The factory would refuse it live: ${why}.` });
    expect(blockerLine("live_refused", undefined)).toEqual({ code: "live_refused", says: "The factory would refuse it live.", next: "Read why with `maku policy explain`." });
  });
});
