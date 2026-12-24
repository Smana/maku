// SPDX-License-Identifier: Apache-2.0

// The run rail's flows for full.html, built on test/fixtures/live-session.jsonl: one implementer
// run, ikely2yk, whose log seqs are 4 (joined) to 27 (the last event; 3 ok and 1 rejected result).
// Its steered count is one past the log's one steer (seq 18), so the card shows "1 earlier".
// The runs before it are facts the log of this room does not hold, so their fromSeq is 0.

import { ghostsAfter } from "../src/flow";
import type { Flow, FlowNode, Milestone } from "../src/summary";

export type FlowName = "default" | "finished" | "split" | "part" | "many" | "merged" | "stopped" | "norun";

export interface FlowFixture { flow: Flow; phase: string }

const none = { ok: 0, failed: 0 };

const scoper: FlowNode = {
  run: "scopera2", persona: "scoper", role: "triager", round: 1, startedAt: "2026-10-04T13:20:00Z", endedAt: "2026-10-04T13:31:00Z",
  fromSeq: 0, toSeq: 0, outcome: "succeeded", microUSD: 40_000, models: ["glm-5.3"], tools: none,
};
// A node's edge names the edge into it, from the node before.
const tester: FlowNode = {
  run: "testerb3", persona: "tester", role: "tester", round: 1, startedAt: "2026-10-04T13:32:00Z", endedAt: "2026-10-04T13:48:00Z",
  fromSeq: 0, toSeq: 0, outcome: "succeeded", models: ["glm-5.3"], tools: none, chat: 1, edge: "plan",
};
const implementer: FlowNode = {
  run: "ikely2yk", persona: "implementer", role: "implementer", round: 1, startedAt: "2026-10-04T13:59:58.050000Z",
  fromSeq: 4, toSeq: 0, model: "glm-5.3", models: ["claude-haiku-4.5", "glm-5.3"], effort: "high", judge: { count: 2, last: "not_yet" }, tools: { ok: 3, failed: 1 }, steered: 2, chat: 3, edge: "failing test",
};
const reviewer: FlowNode = {
  run: "reviewc4", persona: "reviewer", role: "reviewer", round: 1, startedAt: "2026-10-04T14:09:00Z", endedAt: "2026-10-04T14:14:00Z",
  fromSeq: 0, toSeq: 0, outcome: "succeeded", verdict: "approve", models: ["claude-sonnet-4.5"], tools: none, edge: "PR #41",
};

const plan = ["scoper", "tester", "implementer", "reviewer"];

function flow(nodes: FlowNode[], extra: Partial<Flow> = {}): Flow {
  return { plan, nodes, ghosts: ghostsAfter(plan, nodes), ...extra };
}

const ended = (n: FlowNode): FlowNode => ({ ...n, endedAt: "2026-10-04T14:05:00Z", toSeq: 27, outcome: "succeeded" });

const milestones: Milestone[] = [
  { phase: "AwaitingCI", at: "2026-10-04T14:06:00Z", seq: 28 },
  { phase: "AwaitingHuman", at: "2026-10-04T14:12:00Z", seq: 29 },
  { phase: "Done", at: "2026-10-04T14:20:05Z", seq: 30 },
];

export function flowFixture(name: FlowName): FlowFixture {
  switch (name) {
    case "finished":
      return { phase: "Done", flow: flow([scoper, tester, ended(implementer), reviewer], { milestones }) };
    case "split": {
      const s: FlowNode = { ...scoper, fromSeq: 4, toSeq: 27, handoff:"Too big for one pull request: three parts" };
      return { phase: "Done", flow: { plan: ["scoper"], nodes: [s], ghosts: [], split: { of: 3, parts: [
        { index: 1, issue: 52, room: "k2mqx7ba", outcome: "landed" }, { index: 2, issue: 53, room: "p4zt6wce" }] } } };
    }
    case "many": {
      // A long task: retries and several reviewers, so the rail is taller than a window.
      const rev = (i: number): FlowNode => ({ ...reviewer, run: `review${i}`, edge: "PR #41", startedAt: `2026-10-04T14:${10 + i}:00Z`, endedAt: `2026-10-04T14:${11 + i}:00Z` });
      const retry = (i: number): FlowNode => ({ ...ended(implementer), run: `implret${i}`, edge: "retry", startedAt: `2026-10-04T14:${10 + i}:30Z` });
      const nodes = [scoper, tester, ended(implementer), rev(1), rev(2), rev(3), retry(4), rev(5), retry(6), rev(7)];
      return { phase: "AwaitingHuman", flow: { plan, nodes, ghosts: ["merge"], milestones: milestones.slice(0, 2) } };
    }
    // The ended rooms (ended.ts), each as a reader meets it: ?merged, ?stopped, ?norun.
    case "merged":
      return { phase: "Done", flow: flow([scoper, tester,
        { ...ended(implementer), tools: { ok: 212, failed: 7 }, microUSD: 2_310_000, handoff: "The list sorts by status again. The comparator read the label, not the state; `rooms-table.ts` now sorts on the state." },
        { ...reviewer, microUSD: 290_000 }], { milestones }) };
    case "stopped":
      return { phase: "Escalated", flow: flow([{ ...ended(implementer), outcome: "failed", tools: { ok: 402, failed: 31 }, microUSD: 2_640_000 }],
        { milestones: [{ phase: "Escalated", at: "2026-10-04T14:06:00Z", seq: 28 }] }) };
    case "norun":
      return { phase: "Closed", flow: { nodes: [] } };
    case "part":
      return { phase: "Implementing", flow: { ...flow([{ ...implementer, edge: undefined }]), plan: ["implementer", "reviewer"], ghosts: ["reviewer"], parent: { room: "m3pq6xzb", issue: 50, index: 2, of: 3 } } };
    default:
      return { phase: "Implementing", flow: flow([scoper, tester, implementer]) };
  }
}

// flowName reads the page's query: the first of the names it holds, else the default.
export function flowName(params: URLSearchParams): FlowName {
  for (const n of ["finished", "split", "part", "many", "merged", "stopped", "norun"] as const) if (params.has(n)) return n;
  return "default";
}
