// SPDX-License-Identifier: Apache-2.0

import { afterEach, describe, expect, it, vi } from "vitest";
import { mountLanding, type Landing } from "../src/landing";

describe("mountLanding", () => {
  let l: Landing;
  afterEach(() => { l.dispose(); history.replaceState(null, "", "/"); });
  it("asks for nothing without a hash, and tries until the target is there, then never again", () => {
    const land = vi.fn(() => false);
    l = mountLanding(land);
    l.try();
    expect(land).not.toHaveBeenCalled();
    history.replaceState(null, "", "#capability-a%2Fb");
    l.try(); l.try();
    expect(land.mock.calls).toEqual([["capability-a/b"], ["capability-a/b"]]);
    land.mockReturnValue(true);
    l.try(); l.try();
    expect(land).toHaveBeenCalledTimes(3);
  });
  it("starts again for a new address, also after the reader moved", () => {
    const land = vi.fn(() => true);
    l = mountLanding(land);
    history.replaceState(null, "", "#needs-title");
    dispatchEvent(new Event("wheel"));
    l.try();
    expect(land).not.toHaveBeenCalled();
    dispatchEvent(new Event("hashchange"));
    expect(land).toHaveBeenCalledTimes(1);
  });
  it("ignores an address it cannot read", () => {
    const land = vi.fn(() => true);
    l = mountLanding(land);
    history.replaceState(null, "", "#%E0%A4%A");
    expect(() => l.try()).not.toThrow();
    expect(land).not.toHaveBeenCalled();
  });
});
