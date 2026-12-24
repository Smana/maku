import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { absoluteTime, clockEl, clockTime, dayText, plural, setDay, timeText, usd, utcTime } from "../src/format";

const now = Date.parse("2026-12-24T12:00:00Z");

describe.each([["UTC", "25 Dec, 07:15", "25 Dec"], ["Europe/Paris", "25 Dec, 08:15", "25 Dec"], ["Pacific/Auckland", "25 Dec, 20:15", "25 Dec"]])("a reader in %s", (zone, want, day) => {
  beforeEach(() => { vi.stubEnv("TZ", zone); });
  afterEach(() => { vi.unstubAllEnvs(); });
  it("reads one instant in their own zone, one way", () => {
    expect(absoluteTime("2026-12-25T07:15:00Z", now)).toBe(want);
    expect(dayText("2026-12-25T07:15:00Z", now)).toBe(day);
    expect(want.endsWith(clockTime("2026-12-25T07:15:00Z"))).toBe(true);
    expect(utcTime("2026-12-25T07:15:00Z", now)).toBe("25 Dec, 07:15 UTC");
  });
});

describe("absoluteTime", () => {
  it("adds the year only when it is not this one", () => {
    expect(absoluteTime("2025-06-03T12:00:00Z", now)).toMatch(/^3 Jun 2025, \d\d:\d\d$/);
    expect(absoluteTime("2026-06-03T12:00:00Z", now)).toMatch(/^3 Jun, \d\d:\d\d$/);
  });
  it("shows what is not a date as sent", () => {
    for (const f of [absoluteTime, dayText, utcTime]) expect(f("soon", now)).toBe("soon");
    expect(clockTime("soon")).toBe("soon");
  });
});

describe("timeText", () => {
  it.each([
    ["2026-12-24T11:59:30Z", "just now"], ["2026-12-24T09:00:00Z", "3 h ago"], ["2026-12-15T12:00:00Z", "9 d ago"], ["soon", "soon"],
  ])("%s reads %s", (iso, want) => {
    const t = timeText(iso, now);
    expect([t.tagName, t.dateTime, t.textContent, t.title]).toEqual(["TIME", iso, want, iso === "soon" ? "" : absoluteTime(iso, now)]);
  });
  it("is absolute for a future instant", () => expect(timeText("2026-12-25T07:15:00Z", now).textContent).toBe(absoluteTime("2026-12-25T07:15:00Z", now)));
});

it("a message's clock carries its day for hover and assistive technology", () => {
  const t = clockEl("2026-12-23T07:15:00Z", now);
  expect(t.textContent).toMatch(/^\d\d:15$/);
  expect([t.title, t.getAttribute("aria-label")]).toEqual(Array(2).fill(absoluteTime("2026-12-23T07:15:00Z", now)));
});

describe("setDay", () => {
  const msg = () => document.createElement("article");
  const sep = (iso: string, before?: string) => { const m = msg(); setDay(m, iso, before, now); return m.querySelector(".day-sep")?.textContent; };
  it("names a day the message before it was not on", () => {
    expect(sep("2026-12-24T09:00:00Z", "2026-12-23T09:00:00Z")).toBe("24 Dec");
    expect(sep("2026-12-24T09:00:00Z", "2026-12-24T08:00:00Z")).toBeUndefined();
  });
  it("names the day a log opens on, unless it is today", () => {
    expect(sep("2026-12-22T09:00:00Z")).toBe("22 Dec");
    expect(sep("2026-12-24T09:00:00Z")).toBeUndefined();
  });
  it("takes back a day that is no longer due, and never writes it twice", () => {
    const m = msg();
    for (let i = 0; i < 2; i++) setDay(m, "2026-12-24T09:00:00Z", "2026-12-23T09:00:00Z", now);
    expect(m.querySelectorAll(".day-sep")).toHaveLength(1);
    setDay(m, "2026-12-24T09:00:00Z", "2026-12-24T08:00:00Z", now);
    expect(m.querySelector(".day-sep")).toBeNull();
  });
});

it.each([[8_420_000, "$8.42"], [1_234_567_890, "$1,234.57"], [0, "$0.00"], [4_000, "under $0.01"], [1, "under $0.01"], [9_999, "under $0.01"], [10_000, "$0.01"], [5_000_000, "$5.00"]])(
  "%d micro-dollars reads %s", (n, want) => expect(usd(n)).toBe(want));

it("a count agrees with its noun, and groups its thousands", () => {
  expect([plural(1, "file"), plural(0, "file"), plural(17976, "file"), plural(1, "needs you", "need you"), plural(2, "needs you", "need you")])
    .toEqual(["1 file", "0 files", "17,976 files", "1 needs you", "2 need you"]);
});
