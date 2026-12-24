import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { copyButton } from "../src/copy";

const clipboard = (writeText?: (t: string) => Promise<void>) =>
  Object.defineProperty(navigator, "clipboard", { configurable: true, value: writeText ? { writeText } : undefined });
const live = () => document.getElementById("copy-live")?.textContent;

describe("copyButton", () => {
  beforeEach(() => { vi.useFakeTimers(); });
  afterEach(() => { vi.useRealTimers(); Reflect.deleteProperty(navigator, "clipboard"); document.body.replaceChildren(); });

  it("says Copied only once the clipboard took the text, for 2 s", async () => {
    let took = () => {};
    const writeText = vi.fn((_: string) => new Promise<void>((r) => { took = r; }));
    clipboard(writeText);
    let now = "first";
    const b = copyButton("Copy the file", () => now);
    now = "as it is at the press";
    b.click();
    await vi.advanceTimersByTimeAsync(0);
    expect(writeText).toHaveBeenCalledWith("as it is at the press");
    expect(b.textContent).toBe("Copy the file");
    took();
    await vi.advanceTimersByTimeAsync(1999);
    expect([b.textContent, live()]).toEqual(["Copied", "Copied"]);
    await vi.advanceTimersByTimeAsync(1);
    expect([b.textContent, live()]).toEqual(["Copy the file", ""]);
  });

  it("restarts its 2 s on a second press", async () => {
    clipboard(() => Promise.resolve());
    const b = copyButton("Copy", "x");
    b.click();
    await vi.advanceTimersByTimeAsync(1500);
    b.click();
    await vi.advanceTimersByTimeAsync(1500);
    expect(b.textContent).toBe("Copied");
  });

  it.each([["no clipboard", undefined], ["a refused write", () => Promise.reject(new Error("denied"))]])("says so on %s", async (_, write) => {
    clipboard(write);
    const told: boolean[] = [];
    const b = copyButton("Copy", "x", (ok) => told.push(ok));
    b.click();
    await vi.advanceTimersByTimeAsync(0);
    expect(b.textContent).toBe("Copy failed: select the text");
    expect(told).toEqual([false]);
  });
});
