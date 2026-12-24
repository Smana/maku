// SPDX-License-Identifier: Apache-2.0
// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { mountEnded, WAIT_MS } from "../src/ended";
import type { Summary } from "../src/summary";

const sum = (phase: string, state: string): Summary => ({
  apiVersion: "summary/v1", room: "3kq7x2ma", url: "", needsYou: [], actions: [], notes: { untrusted: true, items: [] }, cursor: "seq:9",
  status: { phase, state, run: null, budget: null, pr: null, issue: null, lastVerdict: null },
  flow: { nodes: [{ run: "r1", persona: "implementer", role: "implementer", round: 1, startedAt: "2026-10-04T10:00:00Z", endedAt: "2026-10-04T10:29:00Z",
    fromSeq: 2, toSeq: 9, outcome: "succeeded", tools: { ok: 1, failed: 0 } }] } });
const over = sum("Done", "done"), busy = sum("Reviewing", "running");

const mount = () => {
  const body = document.createElement("div"), main = document.createElement("main");
  const head = document.createElement("div");
  body.append(head, main);
  document.body.replaceChildren(body);
  const opened = vi.fn(), chosen = vi.fn();
  const e = mountEnded(body, head, { select: () => {}, show: () => {}, you: () => undefined, opened, chosen });
  return { e, body, main, opened, chosen, show: () => body.dataset.show };
};

describe("what an opened room shows", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it("waits for the state, the history and the summary, then opens an ended room on its outcome", () => {
    const { e, show, body, main } = mount();
    expect(show()).toBe("wait");
    e.state(false, 9);
    e.history(8);
    e.summary(over);
    expect(show()).toBe("wait");
    e.history(9);
    expect(show()).toBe("outcome");
    expect(e.el.nextElementSibling!.nextElementSibling).toBe(main); // above the transcript's head
    expect(body.querySelector(".outcome h2")!.textContent).toBe("Outcome");
    expect(body.querySelectorAll(".run-row")).toHaveLength(1);
    expect(body.querySelector(".log-toggle")!.getAttribute("aria-expanded")).toBe("false");
  });
  it("says once that the view is chosen", async () => {
    const { e, chosen } = mount();
    await Promise.resolve();
    expect(chosen).not.toHaveBeenCalled();
    e.state(true, 5);
    e.summary(busy);
    await Promise.resolve();
    expect(chosen).toHaveBeenCalledTimes(1);
  });
  it("opens a live room on its log at the first state frame", () => {
    const { e, show } = mount();
    e.state(true, 500);
    expect(show()).toBe("log");
    e.summary(busy);
    expect(show()).toBe("log");
  });
  it("opens a room between two runs on its log", () => {
    const { e, show } = mount();
    e.state(false, 0);
    e.summary(busy);
    expect(show()).toBe("log");
  });
  it.each(["a summary that failed", "a history that never completes"])("falls back to the log on %s", (why) => {
    const { e, show } = mount();
    e.state(false, 9);
    if (why.startsWith("a summary")) { e.history(9); e.summary(undefined); } else { vi.advanceTimersByTime(WAIT_MS); }
    expect(show()).toBe("log");
  });
  it("on a history that never completes, uses the summary it has", () => {
    const { e, show } = mount();
    e.state(false, 9);
    e.summary(over);
    vi.advanceTimersByTime(WAIT_MS);
    expect(show()).toBe("outcome");
  });
  it("leaves the log open when a run ends under a reader, and shows the outcome above it", () => {
    const { e, show, opened } = mount();
    e.state(true, 0);
    e.running(false);
    e.summary(over);
    expect(show()).toBe("both");
    expect(opened).not.toHaveBeenCalled();
  });
  it("hides the outcome and opens the log when a new run starts", () => {
    const { e, show } = mount();
    e.state(false, 0);
    e.summary(over);
    e.running(true);
    expect(show()).toBe("log");
    e.summary(over); // a summary that lags the run
    expect(show()).toBe("log");
  });
  it("opens and folds the log with its button, and opens it for a link", () => {
    const { e, show, body, opened } = mount();
    e.state(false, 0);
    e.summary(over);
    const b = body.querySelector<HTMLButtonElement>(".log-toggle")!;
    expect(b.textContent).toBe("Show the whole log");
    b.click();
    expect([show(), b.textContent, b.getAttribute("aria-expanded")]).toEqual(["both", "Hide the log", "true"]);
    b.click();
    expect(show()).toBe("outcome");
    expect(opened).toHaveBeenCalledTimes(1);
    e.openLog();
    expect(show()).toBe("both");
    e.openLog();
    expect(opened).toHaveBeenCalledTimes(2);
  });
  it("opens the log for a link that lands before the view is chosen", () => {
    const { e, show } = mount();
    e.openLog();
    e.state(false, 0);
    e.summary(over);
    expect(show()).toBe("both");
  });
});
