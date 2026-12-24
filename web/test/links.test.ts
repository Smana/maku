import { describe, expect, it } from "vitest";
import { outLink } from "../src/links";

describe("outLink", () => {
  it("opens a new tab, and says so to the eye and to assistive technology", () => {
    const a = outLink("PR #7", "https://github.com/o/r/pull/7", "chip") as HTMLAnchorElement;
    expect([a.textContent, a.getAttribute("aria-label"), a.target, a.rel, a.className])
      .toEqual(["PR #7 ↗", "PR #7 (opens in a new tab)", "_blank", "noopener noreferrer", "chip"]);
  });
  it.each(["javascript:alert(1)", "http://example.com/", "/r/3kq7x2ma", "not a url"])("keeps %s as text", (url) => {
    const n = outLink("open", url);
    expect([n.nodeType, n.textContent]).toEqual([Node.TEXT_NODE, `open (${url})`]);
  });
  it("sets a hostile label as text", () =>
    expect((outLink("<img src=x>", "https://example.com/") as HTMLElement).querySelector("img")).toBeNull());
});
