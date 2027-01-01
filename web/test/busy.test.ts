import { afterEach, describe, expect, it, vi } from "vitest";
import { busy } from "../src/busy";

const make = () => {
  const b = document.createElement("button");
  b.append(document.createElement("svg"), "Plan");
  document.body.append(b);
  return b;
};
afterEach(() => document.body.replaceChildren());

describe("busy", () => {
  it("disables the button and says what it does until the act settles, then puts it back", async () => {
    const b = make();
    const icon = b.firstChild;
    b.focus();
    let done!: (n: number) => void;
    const p = busy(b, "Planning…", () => new Promise<number>((r) => { done = r; }));
    expect([b.disabled, b.getAttribute("aria-busy"), b.textContent]).toEqual([true, "true", "Planning…"]);
    done(3);
    expect(await p).toBe(3);
    expect([b.disabled, b.hasAttribute("aria-busy"), b.textContent]).toEqual([false, false, "Plan"]);
    expect(b.firstChild).toBe(icon);
    expect(document.activeElement).toBe(b);
  });
  it("gives the focus back without moving the page: the button may be pinned over what is read", async () => {
    const b = make();
    b.focus();
    const focus = vi.spyOn(b, "focus");
    // jsdom leaves the focus on a button that is disabled, where a browser drops it.
    await busy(b, "Planning…", async () => {
      const gone = document.createElement("input");
      document.body.append(gone);
      gone.focus();
      gone.remove();
    });
    expect(focus.mock.calls).toEqual([[{ preventScroll: true }]]);
  });
  it("puts the button back when the act fails, and hands its error on", async () => {
    const b = make();
    await expect(busy(b, "Planning…", async () => { throw new Error("no"); })).rejects.toThrow("no");
    expect([b.disabled, b.hasAttribute("aria-busy"), b.textContent]).toEqual([false, false, "Plan"]);
  });
  it("leaves the focus where the reader took it meanwhile", async () => {
    const b = make();
    const other = document.createElement("input");
    document.body.append(other);
    b.focus();
    await busy(b, "Planning…", async () => { other.focus(); });
    expect(document.activeElement).toBe(other);
  });
});
