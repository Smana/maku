// SPDX-License-Identifier: Apache-2.0

import { afterEach, describe, expect, it, vi } from "vitest";
import { commandText } from "../src/commands";
import { blockerLine, blockerList } from "../src/promote-blockers";

afterEach(() => {
  vi.clearAllTimers();
  vi.useRealTimers();
  Reflect.deleteProperty(navigator, "clipboard");
  document.body.replaceChildren();
  vi.restoreAllMocks();
});

describe("a command to run", () => {
  it("is code with a Copy button that copies it alone", async () => {
    vi.useFakeTimers();
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
    const p = commandText("Run `maku policy drill o/r#PR` on it, with the label `factory/drill`.", "x");
    expect([...p.querySelectorAll("code")].map((c) => c.textContent)).toEqual(["maku policy drill o/r#PR", "factory/drill"]);
    expect(p.querySelectorAll("button")).toHaveLength(1);
    p.querySelector("button")!.click();
    await vi.advanceTimersByTimeAsync(0);
    expect(writeText).toHaveBeenCalledWith("maku policy drill o/r#PR");
    await vi.advanceTimersByTimeAsync(2000);
  });
  it("names the real repository and policy in a blocker's next step", () => {
    const at = { repository: "acme/web", policy: "docs" };
    const says = (code: string) => blockerList([blockerLine(code, undefined, at)]).querySelector("code")!.textContent;
    expect(says("no_drill")).toBe("maku policy drill acme/web#PR");
    expect(says("live_refused")).toBe("maku policy explain acme/web docs");
  });
});
