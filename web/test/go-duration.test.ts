// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from "vitest";
import { durationText, goDuration } from "../src/go-duration";

describe("a duration in a form", () => {
  it.each([
    ["24h0m0s", "1 d"], ["25h30m0s", "1 d 1 h 30 min"], ["12h0m0s", "12 h"], ["30m0s", "30 min"], ["45s", "45 s"], ["0s", "0 s"], ["1.5s", "1.5s"], ["soon", "soon"],
  ])("shows %s as %s", (raw, want) => expect(durationText(raw)).toBe(want));

  it.each([
    ["1 d", "24h"], ["1d", "24h"], ["24h", "24h"], ["24h0m0s", "24h"], ["90 min", "1h30m"], ["1 d 1 h 30 min", "25h30m"], ["2 Days", "48h"], ["1.5h", "1h30m"], ["0", "0s"],
    ["", null], ["1", null], ["1 week", null], ["-1h", null], ["d", null],
  ])("takes %j as %s", (text, want) => expect(goDuration(text)).toBe(want));
});
