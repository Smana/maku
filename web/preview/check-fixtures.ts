// SPDX-License-Identifier: Apache-2.0

// Cloud checks of an invented shop, for the offline page: ?checks is a room where a teammate's
// request waits for the viewer, one check is running and one came back abnormal; ?checks=quiet is
// the same room at rest; ?checks=down cannot read its list. An answer to a press takes a second.

import type { CapabilityActionItem, CapabilityGrantView, CapabilityView } from "../src/api";
import type { CapabilityFinding } from "../src/summary";

const LOGS = { bindingID: "logs-v1", operation: "logs.read", target: "shop-logs", environment: "staging", actionLabel: "Check application logs" };
const DB = { bindingID: "db-v1", operation: "database.health", target: "shop-orders-db", environment: "staging", actionLabel: "Investigate database health" };
const PLAN = { bindingID: "plan-v1", operation: "infra.plan", target: "shop-network", environment: "staging", actionLabel: "Run infrastructure plan" };
const TESTS = { bindingID: "tests-v1", operation: "integration.test", target: "shop-api", environment: "staging", actionLabel: "Run integration tests" };

const ago = (min: number) => new Date(Date.now() - min * 60_000).toISOString();
const LEA = "271828182845";
export const checkRequester = (sub: string) => (sub === LEA ? "@lea" : "you");

const action = (c: typeof LOGS, extra: Partial<CapabilityActionItem> = {}): CapabilityActionItem => ({
  ...c, approval: "preauthorized", summary: `Check ${c.target}: shares only the result with this room.`, audience: "room-history-v1",
  preview: { kind: "request", bindingID: c.bindingID, requestID: "preview", proof: "preview" }, ...extra });
const grant = (c: typeof LOGS, id: string, extra: Partial<CapabilityGrantView>): CapabilityGrantView => ({
  ...c, grantID: id, state: "pending", version: 1, callsSpent: 0, maxCalls: 1, requestedBy: LEA, audience: "room-history-v1",
  scopeDigest: "5d41402abc4b2a76b9719d911017c592", inputDigest: "7d793037a0760186574b0282f2f435e7",
  expiresAt: new Date(Date.now() + 12.5 * 60_000).toISOString(), ...extra });
const finding = (seq: number, c: typeof LOGS, min: number, status: string, text: string): CapabilityFinding => ({
  ...c, seq, at: ago(min), grantID: `done${seq}`, operationID: `op${seq}`, status, sentence: `${c.target}: ${text}` });

export function checkFindings(mode: string): CapabilityFinding[] {
  const quiet = [
    finding(1, LOGS, 95, "normal", "no error spike detected in application logs."),
    finding(2, DB, 26, "no_data", "no complete database connection metric was available for the latest minute."),
    finding(3, LOGS, 4, "normal", "no error spike detected in application logs."),
  ];
  return mode === "quiet" || mode === "down" ? quiet : [...quiet, finding(4, TESTS, 2, "failed", "3 of 41 integration tests failed.")];
}

export function checkAnswers(mode: string): typeof fetch {
  const review = action(DB, { approval: "review", actionLabel: "Request database health check" });
  const full: CapabilityView = {
    actions: [action(LOGS), review, action(TESTS, { disabledReason: "Waiting for a pull request commit to pin.", preview: undefined })],
    grants: [
      grant(PLAN, "previewplan", { canApprove: true, canStop: true, approvePreview: { kind: "approve", grantID: "previewplan" }, rejectPreview: { kind: "reject", grantID: "previewplan" } }),
      grant({ ...LOGS, target: "shop-payments-logs" }, "previewlogs", { state: "active", callsSpent: 1, latestStatus: "reserved", canStop: true }),
    ],
  };
  const view = mode === "quiet" ? { actions: [action(LOGS), review], grants: [] } : full;
  return (async (_url: RequestInfo | URL, init?: RequestInit) => {
    const { kind } = JSON.parse(String(init?.body)) as { kind: string };
    if (mode === "down") return new Response("", { status: 502 });
    if (kind === "list") return Response.json(view);
    await new Promise((res) => setTimeout(res, 1000));
    return Response.json({ error: "kill_switch" }, { status: 503 });
  }) as typeof fetch;
}
