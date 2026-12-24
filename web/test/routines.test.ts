// SPDX-License-Identifier: Apache-2.0

import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it, vi } from "vitest";
import { dayAgo } from "../src/format";
import { checkWords, lastCheckNode } from "../src/routine-words";
import {
  formatCooldown,
  isRoutines,
  mountRoutines,
  sparklineOutcome,
  type RoutineDetail,
  type RoutineOverview,
  type RoutineSparklineDay,
} from "../src/routines";
import { formatCronFact } from "../src/routine-detail";

function makeSparkline(overrides: Record<number, Partial<RoutineSparklineDay>> = {}): RoutineSparklineDay[] {
  return Array.from({ length: 14 }, (_, i) => ({
    date: `2026-11-${String(i + 13).padStart(2, "0")}`,
    merged: 0,
    closed: 0,
    noOp: 0,
    escalated: 0,
    ...overrides[i],
  }));
}

function overview(over: Partial<RoutineOverview> = {}): RoutineOverview {
  return {
    repository: "Smana/cloud-native-ref",
    routine: "dead-links",
    description: "Fix dead external links",
    mode: "pr",
    workflow: "quick",
    probeKind: "dead-links",
    cron: "0 7 * * *",
    paused: false,
    maxOpenPRs: 1,
    maxCostUSD: 2.0,
    openCount: 0,
    nextRunAt: "2026-11-27T07:00:00Z",
    sparkline: makeSparkline({
      10: { merged: 1 },
      11: { noOp: 2 },
      12: { closed: 1, merged: 1 },
      13: { escalated: 1, closed: 1 },
    }),
    rollingMerged: 6,
    rollingClosed: 4,
    rollingNoOp: 2,
    mergeRate: 0.6,
    usdPerMerged: 1.5,
    promptEditURL: "https://github.com/Smana/cloud-native-ref/edit/main/.github/maku/upkeep/dead-links.md",
    promptSHA: "abcdef1234567890abcdef1234567890",
    breakerState: "ok",
    canWrite: true,
    ...over,
  };
}

function detail(over: Partial<RoutineDetail> = {}): RoutineDetail {
  return {
    ...overview(),
    defaultPrompt: "Fix the dead external links.",
    runs: [
      {
        name: "rt-2",
        createdAt: "2026-11-26T07:00:00Z",
        phase: "Done",
        outcome: "accepted",
        roomRef: "3kq7x2ma",
        prURL: "https://github.com/Smana/cloud-native-ref/pull/42",
        prNumber: 42,
        promptSHA: "22222222bbbbbbbb",
        requestedBy: "github:Smana",
        costUSD: 0.85,
      },
      {
        name: "rt-1",
        createdAt: "2026-11-25T07:00:00Z",
        phase: "NoOp",
        outcome: "no_op",
        roomRef: "9ab2cdef",
        promptSHA: "11111111aaaaaaaa",
        requestedBy: "system:scheduler",
        costUSD: 0.35,
      },
    ],
    skips: [
      { slotKey: "2026-11-24T07:00", at: "2026-11-24T07:00:00Z", reason: "open_cap" },
      { slotKey: "2026-11-23T07:00", at: "2026-11-23T07:00:00Z", reason: "upkeep_budget" },
      { slotKey: "2026-11-22T07:00", at: "2026-11-22T07:00:00Z", reason: "probe_refused" },
    ],
    ...over,
  };
}

interface RecordedCall {
  method: string;
  path: string;
  credentials?: RequestCredentials;
  headers?: Record<string, string>;
  body?: string;
}

function fakeFetch(routes: Record<string, Response | unknown>, calls: RecordedCall[] = []): typeof fetch {
  return (async (input: RequestInfo | URL, init?: RequestInit) => {
    const path = String(input);
    const headers: Record<string, string> = {};
    if (init?.headers && !(init.headers instanceof Headers) && !Array.isArray(init.headers)) {
      for (const [k, v] of Object.entries(init.headers)) headers[k] = v;
    }
    calls.push({
      method: init?.method ?? "GET",
      path,
      credentials: init?.credentials,
      headers,
      body: init?.body ? String(init.body) : undefined,
    });
    if (!(path in routes)) {
      return new Response(JSON.stringify({ error: "not_found" }), { status: 404 });
    }
    const v = routes[path];
    if (v instanceof Response) return v.clone();
    return new Response(JSON.stringify(v), { status: 200 });
  }) as typeof fetch;
}

const settle = () => new Promise((r) => setTimeout(r, 0));

describe("routine routes", () => {
  it("matches /routines, /routines/catalog, /routines/<owner>/<name>/<routine>, and /edit", () => {
    expect(isRoutines("/routines")).toBe(true);
    expect(isRoutines("/routines/Smana/cloud-native-ref/dead-links")).toBe(true);
    expect(isRoutines("/routines/catalog")).toBe(true);
    expect(isRoutines("/routines/Smana/cloud-native-ref/dead-links/edit")).toBe(true);
    expect(isRoutines("/settings")).toBe(false);
  });

  it("renders Browse catalog CTA both when 0 routines are configured and when populated", async () => {
    const emptyApp = document.createElement("div");
    await mountRoutines(emptyApp, "/routines", fakeFetch({ "/api/routines": { routines: [] } }));
    const emptyCTA = emptyApp.querySelector<HTMLAnchorElement>('a.routine-catalog-cta[href="/routines/catalog"]');
    expect(emptyCTA).not.toBeNull();
    expect(emptyCTA?.textContent).toContain("Browse catalog");

    const popApp = document.createElement("div");
    await mountRoutines(popApp, "/routines", fakeFetch({ "/api/routines": { routines: [overview()] } }));
    const popCTA = popApp.querySelector<HTMLAnchorElement>('.routines-filters a.routine-catalog-cta[href="/routines/catalog"]');
    expect(popCTA).not.toBeNull();
    expect(popCTA?.textContent).toContain("Browse catalog");
    expect(popApp.querySelector(".routines-toolbar")).toBeNull();
    expect(popApp.querySelector<HTMLDetailsElement>("details.routine-menu")?.open).toBe(false);
    const cfgLink = popApp.querySelector<HTMLAnchorElement>('a.routine-configure-link[href="/routines/Smana/cloud-native-ref/dead-links/edit"]');
    expect(cfgLink).not.toBeNull();
    expect(cfgLink?.textContent).toContain("Configure");
  });

  it("formats Go cooldown durations and common 5-field UTC crons into human-readable labels", () => {
    expect(formatCooldown(undefined)).toBe("none");
    expect(formatCooldown("")).toBe("none");
    expect(formatCooldown("0s")).toBe("none");
    expect(formatCooldown("24h0m0s")).toBe("1 d");
    expect(formatCooldown("12h0m0s")).toBe("12 h");
    expect(formatCooldown("1h30m0s")).toBe("1 h 30 min");
    expect(formatCooldown("30m0s")).toBe("30 min");

    vi.stubEnv("TZ", "UTC");
    expect(formatCronFact("0 7 * * *")).toBe("Daily at 07:00 UTC (0 7 * * *)");
    expect(formatCronFact("0 */6 * * *")).toBe("Every 6 hours (0 */6 * * *)");
    expect(formatCronFact("0 9 * * 1")).toBe("Mondays at 09:00 UTC (0 9 * * 1)");
    expect(formatCronFact("0 3 * * 1,4")).toBe("Mon & Thu at 03:00 UTC (0 3 * * 1,4)");
    vi.unstubAllEnvs();
  });

  it.each([
    ["Asia/Kolkata", "15 7 * * *", "Daily at 07:15 UTC · 12:45 your time (15 7 * * *)"],
    ["Asia/Kolkata", "0 23 * * 1", "Mondays at 23:00 UTC · 04:30 your time, the next day (0 23 * * 1)"],
    ["America/Phoenix", "0 3 * * *", "Daily at 03:00 UTC · 20:00 your time, the day before (0 3 * * *)"],
    ["Asia/Kolkata", "0 */6 * * *", "Every 6 hours (0 */6 * * *)"],
    ["UTC", "15 7 * * *", "Daily at 07:15 UTC (15 7 * * *)"],
  ])("a schedule says the reader's own time too: %s %s", (zone, cron, want) => {
    vi.stubEnv("TZ", zone);
    try { expect(formatCronFact(cron)).toBe(want); } finally { vi.unstubAllEnvs(); }
  });

  it("renders a safe error message on malformed percent-encoded detail URLs", async () => {
    const app = document.createElement("div");
    await expect(mountRoutines(app, "/routines/o/r/%ZZ", fakeFetch({}))).resolves.toBeUndefined();
    expect(app.querySelector(".empty-state h2")?.textContent).toBe("No such routine");
    expect(app.querySelector('a[href="/routines"]')).not.toBeNull();
  });
});

describe("sparkline outcome precedence", () => {
  it("prioritizes escalated > closed > merged > no-op > empty", () => {
    expect(sparklineOutcome({ date: "2026-11-26", merged: 1, closed: 1, noOp: 1, escalated: 1 })).toBe("escalated");
    expect(sparklineOutcome({ date: "2026-11-26", merged: 1, closed: 1, noOp: 1, escalated: 0 })).toBe("closed");
    expect(sparklineOutcome({ date: "2026-11-26", merged: 1, closed: 0, noOp: 1, escalated: 0 })).toBe("merged");
    expect(sparklineOutcome({ date: "2026-11-26", merged: 0, closed: 0, noOp: 1, escalated: 0 })).toBe("no-op");
    expect(sparklineOutcome({ date: "2026-11-26", merged: 0, closed: 0, noOp: 0, escalated: 0 })).toBe("empty");
  });
});

const row = (app: ParentNode, routine: string) => app.querySelector<HTMLElement>(`tbody[data-routine="${routine}"]`)!;
const cellOf = (r: Element, label: string) => r.querySelector<HTMLElement>(`td[data-label="${label}"]`)!;
const press = (host: ParentNode, act: string) => host.querySelector<HTMLButtonElement>(`button[data-act="${act}"]`)!.click();
const detailPath = "/api/routines/Smana/cloud-native-ref/dead-links";

describe("routines overview", () => {
  it("is one table: name, mode, last check, next check, 14 days and a menu, what needs a look first", async () => {
    const app = document.createElement("div");
    await mountRoutines(app, "/routines", fakeFetch({ "/api/routines": { routines: [
      overview({ lastCheck: { at: new Date().toISOString(), reason: "no_op", roomRef: "3kq7x2ma" } }),
      overview({ repository: "acme/docs", routine: "doc-drift", mode: "draft", paused: true, pausedReason: "release freeze", nextRunAt: null, lastCheck: null }),
    ] } }));
    expect([...app.querySelectorAll("thead th")].map((h) => h.textContent)).toEqual(["Routine", "Mode", "Last check", "Next check", "14 days", "Actions"]);
    expect([...app.querySelectorAll<HTMLElement>("tbody")].map((r) => r.dataset.routine)).toEqual(["doc-drift", "dead-links"]);
    const dead = row(app, "dead-links");
    expect(dead.querySelector("a.routine-title")?.getAttribute("href")).toBe("/routines/Smana/cloud-native-ref/dead-links");
    expect(cellOf(dead, "Mode").textContent).toBe("Pull request");
    expect(cellOf(dead, "Last check").textContent).toBe("Today, nothing to do");
    expect(cellOf(dead, "Next check").querySelector("time")?.dateTime).toBe("2026-11-27T07:00:00Z");
    expect(cellOf(dead, "14 days").querySelectorAll(".spark-day")).toHaveLength(14);
    expect(cellOf(dead, "14 days").textContent).toContain("2\u00a0merged");
    expect(dead.querySelector(".state-pill")).toBeNull(); // it runs as usual: nothing to say
    const drift = row(app, "doc-drift");
    expect(drift.querySelector(".state-pill")?.textContent).toBe("Paused");
    expect(drift.textContent).toContain("release freeze");
    expect(cellOf(drift, "Last check").textContent).toBe("No check yet");
    expect(cellOf(drift, "Next check").textContent).toBe("None while paused");
    expect(app.querySelector("article")).toBeNull();
    expect(app.querySelector("summary")?.getAttribute("aria-label")).toBe("Actions for doc-drift in acme/docs");
  });

  it.each([
    [{ mode: "disabled", nextRunAt: null }, "None while disabled"],
    [{ nextRunAt: null, cron: "", on: [{ event: "push" }] }, "When its event happens"],
    [{ nextRunAt: null, cron: "" }, "No schedule"],
  ])("says why there is no next check: %j", async (over, want) => {
    const app = document.createElement("div");
    await mountRoutines(app, "/routines", fakeFetch({ "/api/routines": { routines: [overview(over)] } }));
    expect(cellOf(app, "Next check").textContent).toBe(want);
  });

  it("filters rows, counts them, and clears the filters", async () => {
    const app = document.createElement("div");
    await mountRoutines(app, "/routines", fakeFetch({ "/api/routines": { routines: [
      overview(), overview({ repository: "acme/docs", routine: "doc-drift", mode: "disabled", breakerState: "tripped" }),
    ] } }));
    const shown = () => [...app.querySelectorAll<HTMLElement>("tbody")].filter((r) => !r.hidden).map((r) => r.dataset.routine);
    for (const [name, value, want] of [
      ["repository", "acme/docs", ["doc-drift"]], ["state", "active", ["dead-links"]], ["state", "breaker_paused", ["doc-drift"]],
      ["mode", "disabled", ["doc-drift"]], ["search", "nothing-like-it", []],
    ] as const) {
      const field = app.querySelector<HTMLInputElement>(`[name="${name}"]`)!;
      field.value = value;
      field.dispatchEvent(new Event(name === "search" ? "input" : "change"));
      expect(shown()).toEqual(want);
      expect(app.querySelector(".routines-filter-count")?.textContent).toBe(`${want.length} of 2 routines`);
      press(app, "clear-filters");
      expect(shown()).toHaveLength(2);
    }
  });

  it("runs from the row: mode, ceiling, Confirm; only that row is read again, and the keyboard returns to it", async () => {
    const calls: RecordedCall[] = [];
    const routes: Record<string, unknown> = {
      "/api/routines": { routines: [overview(), overview({ routine: "doc-drift" })] },
      [`${detailPath}/runs`]: new Response(JSON.stringify({ error: "open_cap" }), { status: 409 }),
      [detailPath]: detail({ lastCheck: { at: new Date().toISOString(), reason: "started", roomRef: "3kq7x2ma" } }),
    };
    const app = document.createElement("div");
    document.body.replaceChildren(app);
    await mountRoutines(app, "/routines", fakeFetch(routes, calls));
    const mine = row(app, "dead-links");
    const other = row(app, "doc-drift").firstElementChild;
    expect(app.querySelector("select[name=mode] option[value=propose]")).not.toBeNull(); // the filter's; no row has one
    expect(mine.querySelector("select")).toBeNull();
    press(mine, "run-now");
    const box = mine.querySelector<HTMLElement>(".confirm-box")!;
    expect(box.textContent).toContain("up to $2.00");
    expect(box.querySelector("label")?.textContent).toContain("Run as");
    const mode = box.querySelector("select")!;
    expect(document.activeElement).toBe(mode);
    expect([...mode.options].map((o) => [o.value, o.textContent])).toEqual([["", "Pull request"], ["draft", "Draft PR"], ["propose", "Propose"]]);
    expect(calls.some((c) => c.method === "POST")).toBe(false);

    mode.value = "propose";
    press(box, "confirm-box-confirm");
    await settle(); await settle();
    expect(box.querySelector('[role="alert"]')?.textContent).toBe("Open PR limit reached for this routine.");
    routes[`${detailPath}/runs`] = new Response(JSON.stringify({ task: "rt-1", room: "3kq7x2ma" }), { status: 201 });
    press(box, "confirm-box-confirm");
    await settle(); await settle();
    const sent = calls.filter((c) => c.path.endsWith("/runs")).map((c) => JSON.parse(c.body!) as { mode: string; idempotencyKey: string });
    expect(sent.map((s) => s.mode)).toEqual(["propose", "propose"]);
    expect(sent[0].idempotencyKey).toBe(sent[1].idempotencyKey); // pressed again after a lost answer, it starts one task
    expect(calls.filter((c) => c.path === "/api/routines")).toHaveLength(1);
    expect(mine.querySelector(".confirm-box")).toBeNull();
    expect(mine.querySelector('[role="status"] a')?.getAttribute("href")).toBe("/r/3kq7x2ma");
    expect(cellOf(mine, "Last check").textContent).toBe("Today, started a task");
    expect(document.activeElement).toBe(mine.querySelector("summary"));
    expect(row(app, "doc-drift").firstElementChild).toBe(other);
  });

  it("offers no wider mode than the routine's, and says a paused or tripped one runs anyway", async () => {
    const app = document.createElement("div");
    await mountRoutines(app, "/routines", fakeFetch({ "/api/routines": { routines: [
      overview({ mode: "propose", paused: true }), overview({ routine: "doc-drift", paused: true, breakerState: "tripped" }),
    ] } }));
    press(row(app, "dead-links"), "run-now");
    expect([...row(app, "dead-links").querySelectorAll("option")].map((o) => o.textContent)).toEqual(["Propose"]);
    expect(row(app, "dead-links").querySelector(".confirm-box")?.textContent).toContain("It stays paused afterwards.");
    press(row(app, "doc-drift"), "run-now");
    expect(row(app, "doc-drift").querySelector(".confirm-box")?.textContent).toContain("this run starts anyway");
  });

  it("pauses with a reason and resumes, in the row; a failed read after it still shows the new state", async () => {
    const calls: RecordedCall[] = [];
    const app = document.createElement("div");
    document.body.replaceChildren(app);
    await mountRoutines(app, "/routines", fakeFetch({
      "/api/routines": { routines: [overview()] },
      [`${detailPath}/pause`]: { paused: true, declarativePaused: false, pausedReason: "release freeze" },
      [`${detailPath}/resume`]: { paused: false },
    }, calls));
    const mine = row(app, "dead-links");
    press(mine, "pause");
    const reason = mine.querySelector<HTMLInputElement>('input[name="pauseReason"]')!;
    expect(document.activeElement).toBe(reason);
    expect(reason.closest("label")?.textContent).toBe("Reason (optional)");
    reason.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    expect(mine.querySelector(".confirm-box")).toBeNull();
    expect(document.activeElement).toBe(mine.querySelector("summary"));
    press(mine, "pause");
    mine.querySelector<HTMLInputElement>('input[name="pauseReason"]')!.value = "release freeze";
    press(mine, "confirm-box-confirm");
    await settle(); await settle();
    expect(calls.find((c) => c.path.endsWith("/pause"))?.body).toBe(JSON.stringify({ reason: "release freeze" }));
    expect(mine.querySelector(".state-pill")?.textContent).toBe("Paused");
    expect(mine.querySelector(".routine-paused-reason")?.textContent).toBe("release freeze");
    press(mine, "resume");
    await settle(); await settle();
    expect(calls.find((c) => c.path.endsWith("/resume"))?.body).toBe("{}");
    expect(mine.querySelector(".state-pill")).toBeNull();
    expect(mine.querySelector('[role="status"]')?.textContent).toBe("Resumed dead-links.");
    expect(document.activeElement).toBe(mine.querySelector("summary"));
  });

  it("says why a routine cannot be resumed or run where its configuration decides", async () => {
    const app = document.createElement("div");
    await mountRoutines(app, "/routines", fakeFetch({ "/api/routines": { routines: [
      overview({ paused: true, declarativePaused: true, pausedReason: "declarative" }), overview({ routine: "doc-drift", mode: "disabled" }),
    ] } }));
    expect(row(app, "dead-links").querySelector('[data-act="resume"]')).toBeNull();
    expect(row(app, "dead-links").querySelector(".routine-menu")?.textContent).toContain("Paused in its configuration: resume it there.");
    expect(row(app, "doc-drift").querySelector('[data-act="run-now"]')).toBeNull();
    expect(row(app, "doc-drift").querySelector(".routine-menu")?.textContent).toContain("Disabled in its configuration");
  });

  it("tells a reader once who can run or pause, and gives them no such button", async () => {
    const app = document.createElement("div");
    await mountRoutines(app, "/routines", fakeFetch({ "/api/routines": { routines: [overview({ canWrite: false }), overview({ routine: "doc-drift", canWrite: false })] } }));
    expect([...app.querySelectorAll(".routine-readers")].map((p) => p.textContent)).toEqual([
      "You can look, not run or pause, in Smana/cloud-native-ref: that takes a maintainer with write access."]);
    expect(app.querySelector('[data-act="run-now"], [data-act="pause"]')).toBeNull();
    expect(app.querySelector(".routine-configure-link")?.textContent).toBe("View configuration");
    const mine = document.createElement("div");
    await mountRoutines(mine, "/routines", fakeFetch({ "/api/routines": { routines: [overview()] } }));
    expect(mine.querySelector(".routine-readers")).toBeNull();
  });

  it.each([{ repository: "acme/docs", routine: "bare" }, { repository: "acme/docs", routine: "bare", sparkline: null, mode: null }, {}])(
    "shows a routine with missing fields and the others around it: %j", async (bare) => {
      const app = document.createElement("div");
      await mountRoutines(app, "/routines", fakeFetch({ "/api/routines": { routines: [bare, overview()] } }));
      expect(app.querySelectorAll("tbody")).toHaveLength(2);
      expect(row(app, "dead-links")).not.toBeNull();
      const odd = row(app, bare.routine ?? "");
      expect(["Mode", "Last check", "14 days"].map((l) => cellOf(odd, l).textContent)).toEqual(["—", "—", "—"]);
      expect(odd.textContent).not.toMatch(/undefined|NaN|null/);
    });

  it("draws the routine's own page from a factory that leaves fields out", async () => {
    const app = document.createElement("div");
    await mountRoutines(app, "/routines/acme/docs/bare", fakeFetch({ "/api/routines/acme/docs/bare": { repository: "acme/docs", routine: "bare" } }));
    expect(app.textContent).toContain("No runs recorded yet.");
    expect(app.querySelector("main")?.textContent).not.toMatch(/undefined|NaN/);
  });

  it("renders Retry button on overview fetch error and reloads cleanly", async () => {
    let failedOnce = false;
    const get = (async (input: RequestInfo | URL) => {
      if (!failedOnce && String(input) === "/api/routines") {
        failedOnce = true;
        return new Response(JSON.stringify({ error: "routines_unavailable" }), { status: 503 });
      }
      return new Response(JSON.stringify({ routines: [overview()] }), { status: 200 });
    }) as typeof fetch;
    const app = document.createElement("div");
    await mountRoutines(app, "/routines", get);
    const retry = app.querySelector<HTMLButtonElement>('button[data-act="retry"]')!;
    expect(retry).not.toBeNull();
    retry.click();
    await settle();
    expect(app.querySelectorAll("tbody.routine-row")).toHaveLength(1);
  });
});

describe("a check in words", () => {
  const intake = join(__dirname, "../../internal/factory/intake");
  const skips = readdirSync(intake).filter((f) => f.endsWith(".go") && !f.endsWith("_test.go"))
    .flatMap((f) => [...readFileSync(join(intake, f), "utf8").matchAll(/^(?:const |\t)Skip\w+\s*= "(\w+)"/gm)].map((m) => m[1]));

  it("has words for every reason the scheduler skips a check", () => {
    expect(skips.length).toBeGreaterThan(12);
    for (const s of skips) expect(checkWords(s), s).not.toContain("does not know");
    expect(checkWords("brand_new")).toBe("skipped: a reason this page does not know (brand_new)");
  });

  it("names the pull request it opened and the task it started", () => {
    const at = new Date(Date.now() - 2 * 86_400_000).toISOString();
    const say = (c: Parameters<typeof lastCheckNode>[0]) => { const d = document.createElement("div"); d.append(lastCheckNode(c)); return d; };
    const opened = say({ at, reason: "opened", prNumber: 41, prURL: "https://github.com/acme/docs/pull/41" });
    expect(opened.textContent).toMatch(/^2 days ago, opened #41/);
    expect(opened.querySelector("a")?.getAttribute("href")).toBe("https://github.com/acme/docs/pull/41");
    expect(say({ at, reason: "opened", prURL: "javascript:alert(1)" }).querySelector("a")).toBeNull();
    expect(say({ at, reason: "escalated", roomRef: "3kq7x2ma" }).querySelector("a")?.textContent).toBe("a person is needed");
    expect(say({ at, reason: "open_cap" }).textContent).toBe("2 days ago, skipped: a pull request is still open");
    expect(say(undefined).textContent).toBe("—");
  });

  it("counts calendar days, not hours", () => {
    const now = new Date(2026, 11, 24, 0, 10).getTime();
    const day = (y: number, m: number, d: number, h: number) => dayAgo(new Date(y, m, d, h).toISOString(), now).textContent;
    expect([day(2026, 11, 24, 0), day(2026, 11, 23, 23), day(2026, 11, 18, 1), day(2026, 11, 17, 1)]).toEqual(["Today", "Yesterday", "6 days ago", "17 Dec"]);
  });
});

describe("routine detail and security", () => {
  it("runs and pauses with the same questions as the list, and draws itself again in place", async () => {
    const calls: RecordedCall[] = [];
    const app = document.createElement("div");
    document.body.replaceChildren(app);
    await mountRoutines(app, "/routines/Smana/cloud-native-ref/dead-links", fakeFetch({
      [detailPath]: detail(), [`${detailPath}/runs`]: new Response(JSON.stringify({ task: "rt-3", room: "3kq7x2ma" }), { status: 201 }),
    }, calls));
    expect(app.querySelector("main select")).toBeNull();
    press(app, "run-now");
    expect(app.querySelector(".confirm-box")?.textContent).toContain("up to $2.00");
    press(app, "confirm-box-confirm");
    await settle(); await settle();
    expect(calls.filter((c) => c.path === detailPath)).toHaveLength(2);
    expect(app.querySelector(".routine-notice")?.textContent).toBe("Started: open the task.");
    expect(document.activeElement).toBe(app.querySelector('[data-act="run-now"]'));
  });

  it("renders runs with Room/PR links, prompt SHA change badge, skips, and neutralizes XSS + non-https URLs", async () => {
    const xssDetail = detail({
      description: `<img src=x onerror="alert(1)">`,
      paused: true,
      pausedReason: `<script>alert(2)</script>`,
      defaultPrompt: `<img src=x onerror="alert(3)">`,
      promptEditURL: "javascript:alert(4)",
      runs: [
        {
          name: "rt-2",
          createdAt: "2026-11-26T07:00:00Z",
          phase: "Done",
          outcome: "accepted",
          reason: `<img src=x onerror="alert(5)">`,
          roomRef: "3kq7x2ma",
          prURL: "https://github.com/Smana/cloud-native-ref/pull/42",
          prNumber: 42,
          promptSHA: "22222222bbbbbbbb",
          requestedBy: "github:Smana",
          costUSD: 0.85,
        },
        {
          name: "rt-1",
          createdAt: "2026-11-25T07:00:00Z",
          phase: "Closed",
          outcome: "closed",
          roomRef: "9ab2cdef",
          prURL: "javascript:alert(6)",
          promptSHA: "11111111aaaaaaaa",
          requestedBy: "system:scheduler",
          costUSD: 0.35,
        },
      ],
    });

    const app = document.createElement("div");
    await mountRoutines(
      app,
      "/routines/Smana/cloud-native-ref/dead-links",
      fakeFetch({ "/api/routines/Smana/cloud-native-ref/dead-links": xssDetail }),
    );

    // Zero injected HTML elements (header.brand owns the 2 static brand mark <img>s).
    expect(app.querySelector("main")!.querySelectorAll("img, script")).toHaveLength(0);
    expect(app.querySelectorAll('img[src="x"]')).toHaveLength(0);
    expect(app.textContent).toContain(`<img src=x onerror="alert(1)">`);
    expect(app.textContent).toContain(`<script>alert(2)</script>`);

    // Non-https URLs dropped from anchors.
    const hrefs = [...app.querySelectorAll("a")].map((a) => a.getAttribute("href") ?? "");
    expect(hrefs.some((h) => h.startsWith("javascript:"))).toBe(false);
    expect(hrefs).toContain("/routines");
    expect(hrefs).toContain("/routines/Smana/cloud-native-ref/dead-links/edit");
    expect(hrefs).toContain("/r/3kq7x2ma");
    expect(hrefs).toContain("https://github.com/Smana/cloud-native-ref/pull/42");

    // Prompt SHA change marker between rt-2 and rt-1 (combined inline group).
    const changed = app.querySelectorAll('[data-prompt-changed="true"]');
    expect(changed).toHaveLength(1);
    expect(app.textContent).toContain("prompt changed");
    expect(app.querySelector(".prompt-changed-note")).toBeNull();

    // Humanized schedule, mono Room/PR links, cleaned principals.
    expect(app.querySelector(".routine-detail-facts")?.textContent).toContain(`schedule: ${formatCronFact("0 7 * * *")}`);
    expect(app.querySelector('a.routine-mono[href="/r/3kq7x2ma"]')).not.toBeNull();
    expect(app.querySelector('a.routine-mono[href="https://github.com/Smana/cloud-native-ref/pull/42"]')).not.toBeNull();
    expect(app.querySelector('span[title="github:Smana"]')?.textContent).toBe("@Smana");
    expect(app.querySelector('span[title="system:scheduler"]')?.textContent).toBe("the scheduler");

    // Skip diagnostics.
    expect(app.textContent).toContain("open_cap");
    expect(app.textContent).toContain("upkeep_budget");
    expect(app.textContent).toContain("probe_refused");

    // Valid promptEditURL sits beside prompt disclosures, not in .routine-actions.
    const cleanApp = document.createElement("div");
    await mountRoutines(
      cleanApp,
      "/routines/Smana/cloud-native-ref/dead-links",
      fakeFetch({ "/api/routines/Smana/cloud-native-ref/dead-links": detail({ cooldown: "24h0m0s" }) }),
    );
    expect(cleanApp.querySelector(".routine-actions a.routine-edit-link")).toBeNull();
    expect(cleanApp.querySelector(".routine-prompts-wrap a.routine-github-prompt-link")?.textContent).toContain("Edit prompt on GitHub");
    expect(cleanApp.querySelector(".routine-detail-facts")?.textContent).toContain("cooldown: 1 d");
  });
});
