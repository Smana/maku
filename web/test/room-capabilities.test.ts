// SPDX-License-Identifier: Apache-2.0

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { CapabilityActionItem, CapabilityGrantView, CapabilityView } from "../src/api";
import { mountCapabilities } from "../src/room-capabilities";
import { needCard, needType } from "../src/needs";
import type { CapabilityFinding } from "../src/summary";

function jsonResp(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

describe("room capabilities panel", () => {
  it("stays hidden when no capabilities are available for the viewer", async () => {
    const host = document.createElement("section");
    const get = vi.fn(async () => jsonResp({ actions: [], grants: [] }));
    const ctrl = mountCapabilities(host, "r1234567", { get: get as unknown as typeof fetch });
    await ctrl.refresh("human:bob|collaborator|human:bob|Open");
    expect(host.hidden).toBe(true);
    expect(get).toHaveBeenCalledTimes(1);
  });

  it("runs a pre-authorized check in one click and deduplicates rapid double clicks", async () => {
    const host = document.createElement("section");
    let resolveRun!: (r: Response) => void;
    const preview = {
      kind: "request" as const,
      requestID: "req_1",
      room: "r1234567",
      bindingID: "prod-rds-health",
      expiresAt: "2026-12-21T15:00:00Z",
      proof: "abc123",
    };
    const initial: CapabilityView = {
      actions: [{
        bindingID: "prod-rds-health",
        operation: "database.health",
        target: "prod-orders-db",
        environment: "prod",
        approval: "preauthorized",
        actionLabel: "Check database health",
        summary: "Read CPU, connections, memory, and storage on prod-orders-db.",
        audience: "room-history-v1",
        preview,
      }],
      grants: [],
    };
    const after: CapabilityView = {
      actions: [{
        ...initial.actions[0],
        preview: undefined,
        disabledReason: "Already ran (1/1 calls used).",
      }],
      grants: [],
      message: "Check complete — finding posted to the room.",
    };

    const calls: string[] = [];
    const get = vi.fn((_url: RequestInfo | URL, init?: RequestInit) => {
      const body = JSON.parse(String(init?.body ?? "{}")) as { kind: string };
      calls.push(body.kind);
      if (body.kind === "list") return Promise.resolve(jsonResp(initial));
      return new Promise<Response>((res) => { resolveRun = res; });
    });

    const onUpdated = vi.fn();
    const ctrl = mountCapabilities(host, "r1234567", { get: get as unknown as typeof fetch, onUpdated });
    await ctrl.refresh("human:alice|driver|human:alice|Open");

    expect(host.hidden).toBe(false);
    const btn = host.querySelector<HTMLButtonElement>('button[data-act="cap-run"]')!;
    expect(btn.textContent).toBe("Check database health");
    expect(btn.disabled).toBe(false);

    // Double-click triggers only one request POST.
    btn.click();
    btn.click();
    expect(calls).toEqual(["list", "request"]);

    resolveRun(jsonResp(after));
    await vi.waitFor(() => expect(onUpdated).toHaveBeenCalledTimes(1));

    expect(host.querySelector(".cap-notice")?.textContent).toBe("Check complete — finding posted to the room.");
    expect(host.querySelector(".cap-disabled-reason")?.textContent).toBe("Already ran (1/1 calls used).");
    expect(host.querySelector<HTMLButtonElement>('button[data-act="cap-run"]')!.disabled).toBe(true);
  });

  it("drops a late preview response after driver handoff or identity change", async () => {
    const host = document.createElement("section");
    let resolveAlice!: (r: Response) => void;
    let call = 0;
    const get = vi.fn((_url: RequestInfo | URL, init?: RequestInit) => {
      call++;
      if (call === 1) {
        return new Promise<Response>((res, rej) => {
          resolveAlice = res;
          init?.signal?.addEventListener("abort", () => rej(new DOMException("Aborted", "AbortError")));
        });
      }
      return Promise.resolve(jsonResp({ actions: [], grants: [] }));
    });

    const ctrl = mountCapabilities(host, "r1234567", { get: get as unknown as typeof fetch });
    const p1 = ctrl.refresh("human:alice|driver|human:alice|Open");
    // Handoff to Bob before Alice's list resolves.
    await ctrl.refresh("human:bob|driver|human:bob|Open");
    // Even if Alice's old response tried to settle, it must never render.
    resolveAlice(jsonResp({
      actions: [{
        bindingID: "prod-rds-health",
        operation: "database.health",
        target: "prod-orders-db",
        environment: "prod",
        approval: "preauthorized",
        actionLabel: "Check database health",
        summary: "Read health",
        audience: "room-history-v1",
        preview: { kind: "request", requestID: "req_stale", proof: "stale" },
      }],
      grants: [],
    }));
    await p1;

    expect(host.hidden).toBe(true);
    expect(host.querySelectorAll(".cap-action-card").length).toBe(0);
  });

  it("renders a pending review anchored at #capability-<id> with Approve, Decline, and collapsible details", async () => {
    const host = document.createElement("section");
    const reviewView: CapabilityView = {
      actions: [],
      grants: [{
        grantID: "cap_rev_42",
        bindingID: "prod-rds-reviewed",
        operation: "database.health",
        target: "prod-orders-db",
        environment: "prod",
        state: "pending",
        version: 1,
        callsSpent: 0,
        maxCalls: 1,
        requestedBy: "alice",
        audience: "room-history-v1",
        scopeDigest: "0123456789abcdef0123456789abcdef",
        inputDigest: "fedcba9876543210",
        expiresAt: "2026-12-21T15:00:00Z",
        canApprove: true,
        canStop: true,
        approvePreview: { kind: "approve", grantID: "cap_rev_42", version: 1, requestID: "req_a", proof: "pa" },
        rejectPreview: { kind: "reject", grantID: "cap_rev_42", version: 1, requestID: "req_r", proof: "pr" },
      }],
    };
    const posted: string[] = [];
    const get = vi.fn(async (_url: RequestInfo | URL, init?: RequestInit) => {
      const body = JSON.parse(String(init?.body ?? "{}")) as { kind: string };
      posted.push(body.kind);
      if (body.kind === "approve") return jsonResp({ actions: [], grants: [], message: "Approved — finding posted to the room." });
      return jsonResp(reviewView);
    });

    const ctrl = mountCapabilities(host, "r1234567", { get: get as unknown as typeof fetch });
    await ctrl.refresh("human:carol|collaborator|human:alice|Open");

    const card = host.querySelector<HTMLElement>("#capability-cap_rev_42")!;
    expect(card).not.toBeNull();
    expect(card.querySelector("details.cap-details")?.textContent).toContain("prod-rds-reviewed");
    expect(ctrl.focus("cap_rev_42")).toBe(true);

    const approve = card.querySelector<HTMLButtonElement>('button[data-act="cap-approve"]')!;
    approve.click();
    await vi.waitFor(() => expect(posted).toEqual(["list", "approve"]));
  });

  it("maps capability_approval to blocked in Needs you and wires Review in room focus hand", () => {
    expect(needType("capability_approval")).toBe("blocked");
    const focusCapability = vi.fn();
    const card = needCard({
      kind: "capability_approval",
      id: "cap_rev_42",
      what: "Approve check database health on prod-orders-db (prod)",
      why: "Requested by alice in room r1234567",
      url: "https://rooms.example/r/r1234567#capability-cap_rev_42",
    }, { hands: { focusCapability } });

    expect(card.dataset.type).toBe("blocked");
    const btn = card.querySelector<HTMLButtonElement>('button[data-act="need-capability"]')!;
    expect(btn.textContent).toBe("Review in room");
    btn.click();
    expect(focusCapability).toHaveBeenCalledWith("cap_rev_42");
  });

  it("disables infra.plan while a coding run is active but keeps database.health enabled", async () => {
    const host = document.createElement("section");
    const get = vi.fn(async () => jsonResp({
      actions: [
        {
          bindingID: "infra-plan-v1",
          operation: "infra.plan",
          target: "infra-staging",
          environment: "staging",
          approval: "review",
          summary: "Run Terraform plan on infra-staging",
          actionLabel: "Request plan",
          preview: { kind: "submit", bindingID: "infra-plan-v1", requestID: "req_p", proof: "pp", inputs: { commit: "a".repeat(40) } },
        },
        {
          bindingID: "db-health-v1",
          operation: "database.health",
          target: "payments-prod",
          environment: "production",
          approval: "preauthorized",
          summary: "Check payments-prod database connections",
          actionLabel: "Check database health",
          preview: { kind: "submit", bindingID: "db-health-v1", requestID: "req_h", proof: "ph" },
        },
      ],
      grants: [],
    }));

    const ctrl = mountCapabilities(host, "r1234567", { get: get as unknown as typeof fetch });
    await ctrl.refresh("human:alice|driver|human:alice|Open");

    ctrl.setFindings([], true);
    const planCard = host.querySelector<HTMLElement>('[data-binding="infra-plan-v1"]')!;
    const healthCard = host.querySelector<HTMLElement>('[data-binding="db-health-v1"]')!;
    expect(planCard.querySelector<HTMLButtonElement>("button")?.disabled).toBe(true);
    expect(planCard.textContent).toContain("Wait for active coding run to finish");
    expect(healthCard.querySelector<HTMLButtonElement>("button")?.disabled).toBe(false);

    ctrl.setFindings([], false);
    expect(host.querySelector<HTMLElement>('[data-binding="infra-plan-v1"] button')?.hasAttribute("disabled")).toBe(false);
  });

  it("renders findings newest-first with timestamps and hides completed grants", async () => {
    const host = document.createElement("section");
    const get = vi.fn(async () => jsonResp({
      actions: [],
      grants: [
        {
          grantID: "cap_done_1",
          bindingID: "logs-v1",
          operation: "logs.read",
          target: "aws0-eks-logs",
          environment: "staging",
          state: "active",
          version: 2,
          callsSpent: 1,
          maxCalls: 3,
          requestedBy: "alice",
          audience: "room-history-v1",
          scopeDigest: "0123456789abcdef0123456789abcdef",
          inputDigest: "fedcba9876543210",
          expiresAt: "2026-12-24T19:00:00Z",
          canStop: true,
          latestStatus: "completed",
        },
        {
          grantID: "cap_inflight_2",
          bindingID: "logs-v1",
          operation: "logs.read",
          target: "aws0-eks-logs",
          environment: "staging",
          state: "active",
          version: 1,
          callsSpent: 1,
          maxCalls: 3,
          requestedBy: "alice",
          audience: "room-history-v1",
          scopeDigest: "0123456789abcdef0123456789abcdef",
          inputDigest: "fedcba9876543210",
          expiresAt: "2026-12-24T19:00:00Z",
          canStop: true,
          latestStatus: "reserved",
        },
      ],
    }));

    const ctrl = mountCapabilities(host, "r1234567", { get: get as unknown as typeof fetch });
    await ctrl.refresh("human:alice|driver|human:alice|Open");
    ctrl.setFindings([
      { seq: 10, at: "2026-12-24T17:00:00Z", grantID: "g1", operationID: "op1", bindingID: "logs-v1", operation: "logs.read", target: "aws0-eks-logs", environment: "staging", status: "normal", sentence: "Older finding" },
      { seq: 11, at: "2026-12-24T17:15:00Z", grantID: "g2", operationID: "op2", bindingID: "logs-v1", operation: "logs.read", target: "aws0-eks-logs", environment: "staging", status: "normal", sentence: "Newer finding" },
    ]);

    const grantCards = [...host.querySelectorAll<HTMLElement>(".cap-grant-card")];
    expect(grantCards.map((c) => c.dataset.grant)).toEqual(["cap_inflight_2"]);

    const findingCards = [...host.querySelectorAll<HTMLElement>(".cap-finding-card")];
    expect(findingCards.map((c) => c.querySelector(".cap-summary")?.textContent)).toEqual(["Newer finding", "Older finding"]);
    expect(findingCards[0].querySelector("time.cap-time")?.getAttribute("datetime")).toBe("2026-12-24T17:15:00.000Z");
  });

  it("keeps an open Details open, and the focus, across a refresh", async () => {
    const host = document.createElement("section");
    document.body.replaceChildren(host);
    let calls = 0;
    const get = vi.fn(async () => jsonResp({ actions: [], grants: [{ grantID: "g1", bindingID: "b", operation: "database.health", target: "db", environment: "prod",
      state: "active", audience: "a", scopeDigest: "0123456789abcdef0", expiresAt: "2026-12-21T15:00:00Z", callsSpent: ++calls, maxCalls: 5, canStop: true, latestStatus: "reserved" }] }));
    const ctrl = mountCapabilities(host, "r1234567", { get: get as unknown as typeof fetch });
    await ctrl.refresh();
    host.querySelector("details")!.open = true;
    host.querySelector<HTMLElement>('[data-act="cap-stop"]')!.focus();
    await ctrl.refresh();
    expect(host.textContent).toContain("Calls used2 of 5");
    expect(host.querySelector("details")!.open).toBe(true);
    expect(document.activeElement).toBe(host.querySelector('[data-act="cap-stop"]'));
  });
});

describe("cloud checks, one row per check", () => {
  const NOW = new Date(2026, 11, 24, 17, 20);
  beforeEach(() => { vi.useFakeTimers({ now: NOW, toFake: ["Date"] }); });
  afterEach(() => { vi.useRealTimers(); document.body.replaceChildren(); });
  const at = (h: number, m: number) => new Date(2026, 11, 24, h, m).toISOString();

  const LOGS = { bindingID: "logs-v1", operation: "logs.read", target: "shop-logs", environment: "staging", actionLabel: "Check application logs" };
  const PLAN = { bindingID: "plan-v1", operation: "infra.plan", target: "shop-plan", environment: "staging", actionLabel: "Run infrastructure plan" };
  const DB = { bindingID: "db-v1", operation: "database.health", target: "shop-db", environment: "staging", actionLabel: "Investigate database health" };
  type Check = typeof LOGS;
  const action = (c: Check, extra: Partial<CapabilityActionItem> = {}): CapabilityActionItem => ({
    ...c, approval: "preauthorized", summary: `Read ${c.target}.`, audience: "room-history-v1",
    preview: { kind: "request", bindingID: c.bindingID, requestID: `req-${c.bindingID}`, proof: `proof-${c.bindingID}` }, ...extra });
  const grant = (c: Check, id: string, extra: Partial<CapabilityGrantView> = {}): CapabilityGrantView => ({
    ...c, grantID: id, state: "pending", version: 1, callsSpent: 0, maxCalls: 1, requestedBy: "314159265358", audience: "room-history-v1",
    scopeDigest: "0123456789abcdef0123456789abcdef", inputDigest: "fedcba9876543210", expiresAt: at(17, 32), ...extra });
  const forMe = { canApprove: true, canStop: true, approvePreview: { kind: "approve", proof: "pa" }, rejectPreview: { kind: "reject", proof: "pr" } } as Partial<CapabilityGrantView>;
  let seq = 0;
  const finding = (c: Check, time: string, status: string, sentence: string): CapabilityFinding => ({
    ...c, seq: ++seq, at: time, grantID: `g${seq}`, operationID: `op${seq}`, status, sentence: `${c.target}: ${sentence}` });

  async function panel(view: Partial<CapabilityView>, findings: CapabilityFinding[] = [], respond?: (kind: string) => Response | Promise<Response>) {
    const host = document.createElement("section");
    document.body.replaceChildren(host);
    const get = vi.fn(async (_url: RequestInfo | URL, init?: RequestInit) => {
      const kind = (JSON.parse(String(init?.body)) as { kind: string }).kind;
      return (await respond?.(kind)) ?? jsonResp({ actions: [], grants: [], ...view });
    });
    const ctrl = mountCapabilities(host, "r1234567", { get: get as unknown as typeof fetch, name: (sub) => (sub === "314159265358" ? "@lea" : "you") });
    ctrl.setFindings(findings);
    await ctrl.refresh("human:me|collaborator|human:me|Open");
    const fold = () => host.querySelector<HTMLDetailsElement>(".cap-panel")!;
    const rows = () => [...host.querySelectorAll<HTMLElement>(".cap-row")];
    const act = (name: string) => host.querySelector<HTMLButtonElement>(`button[data-act="${name}"]`)!;
    return { host, ctrl, get, fold, rows, act, line: () => host.querySelector(".cap-panel > summary")!.textContent };
  }

  it("folds two runs of one check into its row, the newest shown and the earlier one behind it", async () => {
    const p = await panel({ actions: [action(LOGS)] }, [
      finding(LOGS, at(16, 52), "normal", "no error spike detected."),
      finding(LOGS, at(17, 14), "normal", "no error spike detected."),
    ]);
    expect(p.rows()).toHaveLength(1);
    const row = p.rows()[0];
    expect(row.querySelector(".cap-name")!.textContent).toBe("Application logs");
    expect(row.querySelector(".cap-latest")!.textContent).toBe("Normal no error spike detected. · 17:14");
    const earlier = row.querySelector<HTMLDetailsElement>("details.cap-earlier")!;
    expect(earlier.open).toBe(false);
    expect(earlier.querySelector("summary")!.textContent).toBe("1 earlier result");
    expect(earlier.querySelector("li")!.textContent).toContain("16:52");
    expect(p.act("cap-run").textContent).toBe("Check again");
    expect(p.act("cap-run").classList.contains("primary")).toBe(false);
  });

  it("is one closed line while nothing needs a look, and still counts what had no data", async () => {
    const quiet = await panel({ actions: [action(LOGS), action(DB)] }, [
      finding(DB, at(16, 52), "no_data", "no metric."), finding(LOGS, at(17, 14), "normal", "no error spike."),
    ]);
    expect([quiet.fold().open, quiet.line()]).toEqual([false, "Cloud checks · 2 checks, nothing abnormal, 1 with no data · last 17:14"]);
    const unused = await panel({ actions: [action(LOGS)] });
    expect([unused.fold().open, unused.line()]).toEqual([false, "Cloud checks · 1 check, not run yet"]);
  });

  it.each<[string, Partial<CapabilityView>, string | undefined, string]>([
    ["a review waits for the viewer", { grants: [grant(PLAN, "g_wait", forMe)] }, undefined, "Cloud checks · 1 waits for you"],
    ["a check is running", { grants: [grant(PLAN, "g_run", { state: "active", latestStatus: "reserved", canStop: true })] }, undefined, "Cloud checks · 1 running"],
    ["the latest result is abnormal", {}, "errors_detected", "Cloud checks · 1 abnormal · last 17:14"],
    ["the latest result is a status this page does not know", {}, "half_broken", "Cloud checks · 1 abnormal · last 17:14"],
  ])("opens by itself when %s", async (_name, view, status, line) => {
    const p = await panel(view, status ? [finding(LOGS, at(17, 14), status, "x")] : []);
    expect([p.fold().open, p.line()]).toEqual([true, line]);
  });

  it("stays closed for a review that waits for somebody else", async () => {
    const p = await panel({ grants: [grant(PLAN, "g_mine", { requestedBy: "me", canStop: true })] });
    expect([p.fold().open, p.line()]).toEqual([false, "Cloud checks · 1 waits for a reviewer"]);
    expect(p.rows()[0].textContent).toContain("You asked to run this on shop-plan. A reviewer has to approve it.");
    expect(p.act("cap-stop").textContent).toBe("Stop this check");
  });

  it("orders rows: waiting for the viewer, running, abnormal, the rest", async () => {
    const p = await panel({
      actions: [action(LOGS)],
      grants: [grant(DB, "g_run", { state: "active", latestStatus: "reserved" }), grant(PLAN, "g_wait", forMe)],
    }, [finding(LOGS, at(17, 0), "normal", "ok"), finding({ ...LOGS, target: "pay-logs" }, at(17, 1), "errors_detected", "12 errors")]);
    expect(p.rows().map((r) => r.querySelector(".cap-name")!.textContent)).toEqual(["Infrastructure plan", "Database health", "Application logs", "Application logs"]);
    expect(p.rows()[2].textContent).toContain("12 errors");
  });

  it("says a request in words, its expiry as a wait, and keeps identifiers under Details", async () => {
    const p = await panel({ grants: [grant(PLAN, "g_wait", forMe)] });
    const row = p.rows()[0];
    const details = row.querySelector("details.cap-details")!;
    expect(details.textContent).toContain("0123456789abcdef");
    const words = row.textContent!.replace(details.textContent!, "");
    expect(words).toContain("@lea asked to run this on shop-plan.");
    expect(words).toContain("Expires in 12 min");
    expect(words).not.toMatch(/infra\.plan|pending|314159265358|plan-v1|T17|Z/);
    expect([...row.querySelectorAll("button")].map((b) => [b.textContent, b.classList.contains("primary")])).toEqual([["Approve and run", true], ["Decline", false]]);
    p.ctrl.tick(NOW.getTime() + 11 * 60_000 + 30_000);
    expect(row.textContent).toContain("Expires in under a minute");
  });

  it("names a check alike from a Run, a Request or no label at all", async () => {
    const name = async (c: Partial<CapabilityActionItem>) => (await panel({ actions: [action(LOGS, c)] })).rows()[0].querySelector(".cap-name")!.textContent;
    expect(await name({ actionLabel: "Check application logs" })).toBe("Application logs");
    expect(await name({ actionLabel: "Request application logs check" })).toBe("Application logs");
    expect(await name({ actionLabel: "Request infrastructure plan" })).toBe("Infrastructure plan");
    expect(await name({ actionLabel: "", operation: "queue.depth_read" })).toBe("Queue depth read");
  });

  it("asks for a check that needs an approval, and says who may give it", async () => {
    const p = await panel({ actions: [action(DB, { approval: "review", actionLabel: "Request database health check" }), action(PLAN, { approval: "independent_review" })] });
    expect([...p.host.querySelectorAll("button")].map((b) => b.textContent)).toEqual(["Request a check", "Request a check"]);
    expect(p.host.querySelector("button.primary")).toBeNull();
    expect(p.rows()[0].textContent).toContain("A reviewer other than you has to approve it.");
    expect(p.rows()[1].textContent).toContain("A reviewer who cannot run it themselves has to approve it.");
  });

  it("shows progress and a refusal in the row that was pressed, and keeps focus there", async () => {
    let answer!: (r: Response) => void;
    const p = await panel({ actions: [action(LOGS), action(DB)] }, [], (kind) => (kind === "request" ? new Promise((res) => { answer = res; }) : undefined as never));
    p.fold().open = true;
    const press = () => p.rows()[1].querySelector<HTMLButtonElement>('[data-act="cap-run"]')!;
    press().focus();
    press().click();
    expect(p.rows().map((r) => r.querySelector(".cap-notice")?.textContent ?? "")).toEqual(["", "Running the check…"]);
    expect(document.activeElement).toBe(press());
    answer(jsonResp({ error: "kill_switch" }, 503));
    await vi.waitFor(() => expect(p.rows()[1].querySelector(".cap-notice")!.textContent).toBe("Paused by the platform kill switch."));
    expect(p.rows()[0].querySelector(".cap-notice")).toBeNull();
    expect(document.activeElement).toBe(press());
    expect(p.host.querySelector(".cap-live")!.textContent).toBe("Paused by the platform kill switch.");
  });

  it("says the check did not run when the session has ended", async () => {
    const p = await panel({ actions: [action(LOGS)] }, [], (kind) => (kind === "request" ? new Response("", { status: 401 }) : undefined as never));
    p.act("cap-run").click();
    await vi.waitFor(() => expect(p.host.querySelector(".cap-notice")!.textContent).toBe("The check did not run: you are signed out."));
  });
  it("says a refusal it has no words for with its code", async () => {
    const p = await panel({ actions: [action(LOGS)] }, [], (kind) => (kind === "request" ? jsonResp({ error: "quota_reached" }, 409) : undefined as never));
    p.act("cap-run").click();
    await vi.waitFor(() => expect(p.host.querySelector(".cap-notice")!.textContent).toBe("The check did not run. Something this page does not know (quota_reached)."));
  });

  it.each<[string, () => Response]>([
    ["a 502", () => jsonResp({ error: "capabilities_unavailable" }, 502)],
    ["no network", () => { throw new TypeError("Failed to fetch"); }],
  ])("says so with a Retry when the list cannot be read: %s", async (_name, fail) => {
    let down = true;
    const p = await panel({ actions: [action(LOGS)] }, [], () => (down ? fail() : undefined as never));
    expect(p.host.hidden).toBe(false);
    expect(p.host.querySelector(".fetch-error")!.textContent).toContain("Could not read this room's cloud checks.");
    down = false;
    p.act("retry").click();
    await vi.waitFor(() => expect(p.rows()).toHaveLength(1));
    expect(p.host.querySelector(".fetch-error")).toBeNull();
  });

  it.each([403, 404])("shows nothing on a %i, so no target is revealed", async (status) => {
    const p = await panel({}, [], () => jsonResp({ error: "not_permitted" }, status));
    expect(p.host.hidden).toBe(true);
    expect(p.host.textContent).toBe("");
  });

  it("keeps open folds and focus through a refresh", async () => {
    const p = await panel({ actions: [action(LOGS)] }, [finding(LOGS, at(16, 0), "normal", "a"), finding(LOGS, at(17, 0), "normal", "b")]);
    p.fold().querySelector("summary")!.click();
    p.host.querySelector<HTMLDetailsElement>("details.cap-earlier")!.open = true;
    p.act("cap-run").focus();
    const before = p.act("cap-run");
    await p.ctrl.refresh("human:me|collaborator|human:me|Open");
    expect(p.act("cap-run")).not.toBe(before);
    expect([p.fold().open, p.host.querySelector<HTMLDetailsElement>("details.cap-earlier")!.open]).toEqual([true, true]);
    expect(document.activeElement).toBe(p.act("cap-run"));
  });

  it("drops every signed preview at once when the viewer changes, an open fold kept", async () => {
    let late!: (r: Response) => void;
    let lists = 0;
    const p = await panel({ actions: [action(LOGS)], grants: [grant(PLAN, "g_wait", forMe)] },
      [finding(LOGS, at(16, 0), "normal", "a"), finding(LOGS, at(17, 0), "normal", "b")],
      () => (++lists > 1 ? new Promise((res) => { late = res; }) : undefined as never));
    p.host.querySelector<HTMLDetailsElement>("details.cap-earlier")!.open = true;
    const stale = p.act("cap-approve");
    const next = p.ctrl.refresh("human:other|watcher|human:me|Open"); // its answer is not in yet
    expect(p.host.querySelectorAll("button")).toHaveLength(0);
    stale.click();
    expect(p.get).toHaveBeenCalledTimes(2); // the two lists: the old approval was never sent
    expect(p.host.querySelector<HTMLDetailsElement>("details.cap-earlier")!.open).toBe(true);
    late(jsonResp({ actions: [], grants: [] }));
    await next;
  });

  it("opens the fold for a link to a request", async () => {
    const p = await panel({ grants: [grant(PLAN, "g_mine", { requestedBy: "me", canStop: true })] });
    expect(p.fold().open).toBe(false);
    expect(p.ctrl.focus("g_mine")).toBe(true);
    expect(p.fold().open).toBe(true);
    expect(document.activeElement).toBe(p.act("cap-stop"));
  });
});
