// SPDX-License-Identifier: Apache-2.0
// @vitest-environment jsdom
import { describe, expect, it } from "vitest";
import { isEnded, renderOutcome } from "../src/outcome";
import type { FlowNode, Summary } from "../src/summary";

const node = (o: Partial<FlowNode> = {}): FlowNode => ({ run: "r1", persona: "implementer", role: "implementer", round: 1,
  startedAt: "2026-10-04T10:00:00Z", endedAt: "2026-10-04T10:29:00Z", fromSeq: 2, toSeq: 90, outcome: "succeeded", tools: { ok: 40, failed: 3 }, ...o });
const pr = { number: 41, url: "https://github.com/acme/shop/pull/41" };
const sum = (status: Partial<Summary["status"]>, flow?: Partial<NonNullable<Summary["flow"]>>): Summary => ({
  apiVersion: "summary/v1", room: "3kq7x2ma", url: "", needsYou: [], actions: [], notes: { untrusted: true, items: [] }, cursor: "seq:90",
  status: { phase: "Done", run: null, budget: null, pr: null, issue: null, lastVerdict: null, ...status },
  ...(flow ? { flow: { nodes: [node()], ...flow } } : {}) });
const facts = (s: Summary) => {
  const root = document.createElement("div");
  renderOutcome(root, s);
  return Object.fromEntries([...root.querySelectorAll("dt")].map((dt) => [dt.textContent, dt.nextElementSibling!.textContent]));
};
const done = [{ phase: "Done", at: "2026-10-04T10:42:00Z", seq: 88 }];

describe("the Outcome block", () => {
  it("says a merge's time and who merged it", () => {
    const got = facts(sum({ pr: { ...pr, mergedBy: "lea" }, spend: { usedMicroUSD: 2_640_000, limitMicroUSD: 5_100_000 }, spendFinal: true,
      evidence: { head: "abc1234def", checks: { round: 1, seconds: 60, steps: [
        { name: "a", result: "pass", seconds: 1, ci: "a" }, { name: "b", result: "pass", seconds: 1, ci: "b" }, { name: "c", result: "timeout", seconds: 1, ci: "c" }] } } },
    { milestones: done }));
    expect(got.Result).toMatch(/^Merged by @lea · /);
    expect(got["Pull request"]).toBe("#41 ↗");
    expect(got.Checks).toBe("2 passed, 1 timed out, on abc1234");
    expect(got.Cost).toBe("$2.64 of $5.10 (52 %) · 1 run, 29 min");
    expect(got).not.toHaveProperty("Why it stopped");
  });
  // The factory sets mergedHow for its own merges alone: without it, an App is named, never taken for Maku.
  it.each([
    ["acme-merger[bot]", "class", "Merged by Maku, under its policy"],
    ["acme-merger[bot]", "approved", "Merged by Maku, after a maintainer's approval"],
    ["renovate[bot]", undefined, "Merged by renovate"],
    ["github-merge-queue[bot]", undefined, "Merged by github-merge-queue"],
  ])("names who merged: %s, %s", (mergedBy, mergedHow, want) => {
    const s = sum({ pr: { ...pr, mergedBy }, policy: { mode: "live", how: "x", ...(mergedHow ? { mergedHow: mergedHow as "class" } : {}) } }, {});
    expect(facts(s).Result).toBe(want);
  });
  it("says merged alone in a room whose log names nobody", () => {
    expect(facts(sum({ pr }, {})).Result).toBe("Merged");
  });
  it.each<[string, Partial<Summary["status"]>, Partial<NonNullable<Summary["flow"]>> | undefined, string]>([
    ["escalated with no pull request", { phase: "Escalated" }, {}, "Stopped before opening a pull request"],
    ["escalated with one", { phase: "Escalated", pr }, {}, "Stopped after opening its pull request"],
    ["stopped", { phase: "Stopped", state: "stopped" }, {}, "Stopped before opening a pull request"],
    ["stopped in Closed form", { phase: "Closed", reasonCode: "cancelled" }, {}, "Cancelled before opening a pull request"],
    ["closed with no run", { phase: "Closed" }, undefined, "Closed before any run started"],
    ["rejected", { phase: "Rejected" }, {}, "Rejected"],
    ["reverted", { phase: "Reverted", pr }, {}, "Merged, then reverted"],
    ["nothing to change", { phase: "NoOp" }, {}, "Finished: nothing to change"],
    ["waiting on a review", { phase: "AwaitingHuman", state: "waiting_for_human", pr }, {}, "Pull request ready for a maintainer"],
    ["a room with no task", { phase: "Idle", state: "waiting_for_human" }, {}, "The last run finished"],
    ["a room whose run failed", { phase: "Idle" }, { nodes: [node({ outcome: "failed" })] }, "The last run failed"],
  ])("names the result: %s", (_, status, flow, want) => {
    expect(facts(sum(status, flow)).Result).toBe(want);
  });
  // A sealed room's phase is the room's own: what its task came to is in the milestones.
  it("reads a sealed room's result from its task's last milestone", () => {
    const at = "2026-10-04T10:42:00Z";
    expect(facts(sum({ phase: "Sealed", pr: { ...pr, mergedBy: "lea" } }, { milestones: [...done, { phase: "Closed", at, seq: 90 }] })).Result).toMatch(/^Merged by @lea/);
    expect(facts(sum({ phase: "Closed" }, { milestones: [{ phase: "NoOp", at, seq: 80 }] })).Result).toBe("Finished: nothing to change");
  });
  it("says why it stopped, with the figures when a budget did it", () => {
    expect(facts(sum({ phase: "Escalated", reason: "too little task budget left for a run", reasonCode: "budget-task", budget: { usedTokens: 8_400_000, limitTokens: 3_000_000 } }, {}))["Why it stopped"])
      .toBe("Too little task budget left for a run: 8.4 M tokens used, limit 3 M");
    expect(facts(sum({ phase: "Escalated", reason: "the agent stopped on an error", budget: { usedTokens: 1, limitTokens: 2 } }, {}))["Why it stopped"]).toBe("The agent stopped on an error");
    expect(facts(sum({ phase: "Escalated", reasonCode: "never_heard_of" }, {}))["Why it stopped"]).toBe("Something this page does not know (never_heard_of)");
    expect(facts(sum({ phase: "Closed", reasonCode: "ci_red" }, { milestones: [{ phase: "Escalated", at: "2026-10-04T10:40:00Z", seq: 80 }] }))["Why it stopped"]).toBe("CI stayed red after the fix runs");
    expect(facts(sum({ phase: "Closed", reasonCode: "stopped_by_label" }, {}))["Why it stopped"]).toBe("A maintainer applied factory/stop");
  });
  it("names a filed or ready proposal, links its issue, and omits why it stopped", () => {
    const issue = { number: 1253, url: "https://github.com/Smana/maku/issues/1253", labelledBy: "smana" };
    const filedRoot = document.createElement("section");
    renderOutcome(filedRoot, sum({ phase: "Closed", state: "done", reasonCode: "proposal_filed", issue }, { milestones: done }));
    const filed = Object.fromEntries([...filedRoot.querySelectorAll("dt")].map((dt) => [dt.textContent, dt.nextElementSibling!.textContent]));
    expect(filed.Result).toBe("Proposal filed");
    expect(filed.Proposal).toBe("#1253 ↗");
    expect(filed).not.toHaveProperty("Why it stopped");
    expect(filedRoot.querySelector<HTMLAnchorElement>("dd a")!.href).toBe(issue.url);

    const ready = facts(sum({ phase: "Closed", state: "done", reasonCode: "proposal_ready", issue }, { milestones: done }));
    expect(ready.Result).toBe("Proposal ready");
    expect(ready.Proposal).toBe("#1253 ↗");
    expect(ready).not.toHaveProperty("Why it stopped");

    const noIssue = facts(sum({ phase: "Closed", state: "done", reasonCode: "proposal_filed" }, { milestones: done }));
    expect(noIssue.Result).toBe("Proposal filed");
    expect(noIssue).not.toHaveProperty("Proposal");
    expect(noIssue).not.toHaveProperty("Why it stopped");

    const otherDone = facts(sum({ phase: "Closed", state: "done", reasonCode: "findings_posted", issue }, { milestones: done }));
    expect(otherDone.Result).toBe("Finished");
    expect(otherDone).not.toHaveProperty("Proposal");
    expect(otherDone).not.toHaveProperty("Why it stopped");

    const closedNoOp = facts(sum({ phase: "Closed", reasonCode: "no_change" }, { milestones: [{ phase: "NoOp", at: "2026-10-04T10:42:00Z", seq: 80 }] }));
    expect(closedNoOp.Result).toBe("Finished: nothing to change");
    expect(closedNoOp).not.toHaveProperty("Why it stopped");

    const closedMerged = facts(sum({ phase: "Closed", pr, reasonCode: "merged" }, { milestones: [{ phase: "Merged", at: "2026-10-04T10:42:00Z", seq: 80 }] }));
    expect(closedMerged).not.toHaveProperty("Why it stopped");
  });
  it("rebuilds when a proposal issue link arrives after the first render", () => {
    const root = document.createElement("section");
    renderOutcome(root, sum({ phase: "Closed", state: "done", reasonCode: "proposal_filed" }, { milestones: done }));
    expect(root.querySelector("dd a")).toBeNull();
    const issue = { number: 1253, url: "https://github.com/Smana/maku/issues/1253" };
    renderOutcome(root, sum({ phase: "Closed", state: "done", reasonCode: "proposal_filed", issue }, { milestones: done }));
    expect(root.querySelector<HTMLAnchorElement>("dd a")!.href).toBe(issue.url);
  });
  it("leaves out what the broker does not hold", () => {
    expect(facts(sum({ phase: "Closed" }))).toEqual({ Result: "Closed before any run started" });
  });
  it("labels the agent's own words, and sets them as text", () => {
    const root = document.createElement("div");
    renderOutcome(root, sum({ pr }, { nodes: [node({ handoff: "Fixed <b>it</b> in `sort.ts`" }), node({ run: "r2", role: "reviewer", persona: "reviewer", verdict: "approve" })] }));
    const last = [...root.querySelectorAll("dt")].at(-1)!;
    expect(last.textContent).toBe("The implementer reports");
    expect(last.nextElementSibling!.textContent).toBe("Fixed <b>it</b> in sort.ts");
    expect(root.querySelector("b")).toBeNull();
    expect(last.nextElementSibling!.querySelector("code")?.textContent).toBe("sort.ts");
  });
  it("is a region named by its heading, its pull request a link", () => {
    const root = document.createElement("section");
    renderOutcome(root, sum({ pr }, {}));
    const h = root.querySelector("h2")!;
    expect(h.textContent).toBe("Outcome");
    expect(root.getAttribute("aria-labelledby")).toBe(h.id);
    expect(root.querySelector<HTMLAnchorElement>("dd a")!.href).toBe(pr.url);
  });
  it("keeps its nodes when nothing changed, so a focused link stays focused", () => {
    const root = document.createElement("section");
    renderOutcome(root, sum({ pr }, {}));
    const a = root.querySelector("a");
    renderOutcome(root, sum({ pr }, {}));
    expect(root.querySelector("a")).toBe(a);
  });
});

describe("whether a room has ended", () => {
  it.each<[string, Partial<Summary["status"]>, Partial<NonNullable<Summary["flow"]>> | undefined, boolean]>([
    ["merged", { phase: "Done", state: "done" }, {}, true],
    ["escalated", { phase: "Escalated", state: "waiting_for_human" }, {}, true],
    ["asking about an issue it needs", { phase: "Escalated", state: "waiting_for_human", waitsFor: { issue: 12, why: "dropped" } }, {}, false],
    ["stopped", { phase: "Stopped", state: "stopped" }, {}, true],
    ["closed, no run", { phase: "Closed" }, undefined, true],
    ["waiting on a maintainer after a run", { phase: "AwaitingHuman", state: "waiting_for_human" }, {}, true],
    ["waiting on a plan, no run yet", { phase: "AwaitingHuman", state: "waiting_for_human" }, { nodes: [] }, false],
    ["a run on", { phase: "Implementing", state: "running" }, { nodes: [node({ endedAt: undefined, outcome: undefined })] }, false],
    ["between two runs", { phase: "Reviewing", state: "running" }, {}, false],
    ["waiting on CI", { phase: "AwaitingCI", state: "running" }, {}, false],
    ["queued", { phase: "Queued", state: "queued" }, { nodes: [] }, false],
    ["a new room", { phase: "Open" }, undefined, false],
  ])("%s: %#", (_, status, flow, want) => {
    expect(isEnded(sum(status, flow))).toBe(want);
  });
});
