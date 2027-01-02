import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { copyButton } from "../src/copy";

const clipboard = (writeText?: (t: string) => Promise<void>) =>
  Object.defineProperty(navigator, "clipboard", { configurable: true, value: writeText ? { writeText } : undefined });
const live = () => document.getElementById("copy-live")?.textContent;

describe("copyButton", () => {
  beforeEach(() => { vi.useFakeTimers(); });
  afterEach(() => {
    vi.clearAllTimers();
    vi.useRealTimers();
    vi.unstubAllGlobals();
    Reflect.deleteProperty(navigator, "clipboard");
    document.body.replaceChildren();
  });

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

  it("bails out cleanly when a connected button is disconnected before the reset timer or clipboard settles", async () => {
    let resolvePending!: () => void;
    const writeText = vi
      .fn<(_: string) => Promise<void>>()
      .mockResolvedValueOnce()
      .mockImplementationOnce(() => new Promise<void>((r) => { resolvePending = r; }));
    clipboard(writeText);

    const b1 = copyButton("Copy", "x");
    document.body.append(b1);
    b1.click();
    await vi.advanceTimersByTimeAsync(0);
    expect([b1.textContent, live()]).toEqual(["Copied", "Copied"]);

    b1.remove();
    document.getElementById("copy-live")!.textContent = "Other announcement";
    await vi.advanceTimersByTimeAsync(2000);
    expect(b1.textContent).toBe("Copied");
    expect(live()).toBe("Other announcement");

    const told: boolean[] = [];
    const b2 = copyButton("Copy", "y", (ok) => told.push(ok));
    document.body.append(b2);
    b2.click();
    b2.remove();
    resolvePending();
    await vi.advanceTimersByTimeAsync(2000);
    expect(b2.textContent).toBe("Copy");
    expect(live()).toBe("Other announcement");
    expect(told).toEqual([]);
  });

  it("bails out cleanly when document is absent on teardown", async () => {
    let resolvePending!: () => void;
    const writeText = vi
      .fn<(_: string) => Promise<void>>()
      .mockResolvedValueOnce()
      .mockImplementationOnce(() => new Promise<void>((r) => { resolvePending = r; }));
    clipboard(writeText);

    const b1 = copyButton("Copy", "x");
    document.body.append(b1);
    b1.click();
    await vi.advanceTimersByTimeAsync(0);
    expect(b1.textContent).toBe("Copied");

    const b2 = copyButton("Copy", "y");
    document.body.append(b2);
    b2.click();

    vi.stubGlobal("document", undefined);
    resolvePending();
    await expect(vi.advanceTimersByTimeAsync(2000)).resolves.not.toThrow();
    expect(b1.textContent).toBe("Copied");
    expect(b2.textContent).toBe("Copy");
  });
});
