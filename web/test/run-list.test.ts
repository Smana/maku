// SPDX-License-Identifier: Apache-2.0
// @vitest-environment jsdom
import { describe, expect, it, vi } from "vitest";
import type { RoomEvent } from "../src/conn";
import { mountRunList } from "../src/run-list";
import type { FlowNode } from "../src/summary";

const node = (o: Partial<FlowNode>): FlowNode => ({ run: "r1", persona: "implementer", role: "implementer", round: 1, startedAt: "2026-10-04T10:00:00Z",
  endedAt: "2026-10-04T10:29:00Z", fromSeq: 2, toSeq: 90, outcome: "succeeded", tools: { ok: 409, failed: 3 }, microUSD: 2_640_000, ...o });
const ev = (seq: number, at: string, type: string, payload: unknown, id = "github:lea", kind = "human"): RoomEvent => ({
  v: 1, id: String(seq), seq, roomId: "3kq7x2ma", type, origin: "web", ts: `2026-10-04T${at}:00Z`, redactions: [], actor: { kind, id }, payload });
const mount = () => {
  const select = vi.fn(), show = vi.fn();
  const list = mountRunList({ select, show, you: () => "human:me" });
  document.body.replaceChildren(list.el);
  return { list, select, show, rows: () => [...list.el.querySelectorAll("li")].map((l) => l.textContent) };
};

describe("the list of runs", () => {
  it("gives each run one closed row: role, how it ended, duration, tool calls, failures, cost", () => {
    const { list, select } = mount();
    list.set([node({}), node({ run: "r2", persona: "reviewer", role: "reviewer", round: 2, verdict: "approve", startedAt: "2026-10-04T10:30:00Z", endedAt: "2026-10-04T10:34:00Z",
      tools: { ok: 1, failed: 0 }, microUSD: 80_000, fromSeq: 91, toSeq: 120 })]);
    const [a, b] = [...list.el.querySelectorAll<HTMLButtonElement>("button.run-row")];
    expect(a.querySelector(".run-name")!.textContent).toBe("implementer");
    expect(a.querySelector(".rail-chip")!.textContent).toBe("✓ finished");
    expect(a.querySelector(".run-facts")!.textContent).toBe("29 min · 412 tool calls · 3 failed · $2.64");
    expect(b.querySelector(".run-name")!.textContent).toBe("reviewer · round 2");
    expect(b.querySelector(".rail-chip")!.textContent).toBe("✓ approve");
    expect(b.querySelector(".run-facts")!.textContent).toBe("4 min · 1 tool call · $0.08");
    b.click();
    expect(select).toHaveBeenCalledWith("r2");
  });
  it("leaves out what a run's record lacks", () => {
    const { list } = mount();
    list.set([node({ startedAt: undefined, endedAt: undefined, microUSD: undefined, tools: { ok: 0, failed: 0 }, outcome: "failed" })]);
    expect(list.el.querySelector(".run-facts")!.textContent).toBe("");
    expect(list.el.querySelector(".rail-chip")!.textContent).toBe("failed");
  });
  it("puts people's messages and decisions between the runs, in time order", () => {
    const { list, show, rows } = mount();
    list.apply(ev(1, "09:59", "message", { text: "Sort by status" }));
    list.apply(ev(40, "10:10", "message", { text: "working" }, "agent:r1", "agent"));
    list.apply(ev(41, "10:12", "message", { text: "@maku ping", kind: "team_comment" }));
    list.apply(ev(50, "10:20", "approval_requested", { approvalId: "a", class: "forge.push" }, "agent:r1", "agent"));
    list.apply(ev(51, "10:21", "approval_decided", { approvalId: "a", decision: "approved" }));
    list.apply(ev(95, "10:31", "message", { text: "Check\nthe tests" }, "human:me"));
    list.set([node({}), node({ run: "r2", persona: "reviewer", role: "reviewer", startedAt: "2026-10-04T10:30:00Z", endedAt: "2026-10-04T10:34:00Z", fromSeq: 91 })]);
    expect(rows().map((t) => t!.replace(/ \d+ Oct.*$/, ""))).toEqual([
      "@lea Sort by status", "implementer✓ finished29 min · 412 tool calls · 3 failed · $2.64", "@lea approved a push",
      "reviewer✓ finished4 min · 412 tool calls · 3 failed · $2.64", "You Check the tests"]);
    list.el.querySelectorAll<HTMLButtonElement>("button.run-said")[1].click();
    expect(show).toHaveBeenCalledWith(51);
  });
  it("takes an event that comes after the list is drawn, once", () => {
    const { list, rows } = mount();
    list.set([node({})]);
    const e = ev(92, "10:40", "message", { text: "Thanks" });
    list.apply(e);
    list.apply(e);
    expect(rows()).toHaveLength(2);
  });
  it("sets a message as text, and says where the ones it lacks are", () => {
    const { list } = mount();
    list.apply(ev(700, "10:40", "message", { text: "<img src=x>" }));
    list.set([node({})]);
    expect(list.el.querySelector("img")).toBeNull();
    expect(list.el.querySelector(".run-list-earlier")!.textContent).toBe("Older messages are in each run's own log.");
    const full = mount();
    full.list.apply(ev(1, "09:59", "message", { text: "hi" }));
    full.list.set([node({})]);
    expect(full.list.el.querySelector(".run-list-earlier")).toBeNull();
  });
  it("takes in older events loaded later: their messages, what a decision was about, and no more missing", () => {
    const { list, rows } = mount();
    list.apply(ev(51, "10:21", "approval_decided", { approvalId: "a", decision: "approved" }));
    list.set([node({ fromSeq: 40, startedAt: "2026-10-04T10:15:00Z" })]);
    expect(rows()[1]).toContain("@lea approved an action");
    list.apply(ev(1, "09:58", "state_changed", {}, "system:factory", "system"));
    list.apply(ev(2, "09:59", "message", { text: "Sort by status" }));
    list.apply(ev(50, "10:20", "approval_requested", { approvalId: "a", class: "forge.push" }, "agent:r1", "agent"));
    expect(list.el.querySelector(".run-list-earlier")).toBeNull();
    expect(rows()[0]).toContain("Sort by status");
    expect(rows()[2]).toContain("@lea approved a push");
  });
  it("keeps the focus on a row through a refresh, and rebuilds nothing when nothing changed", () => {
    const { list } = mount();
    list.set([node({})]);
    const row = list.el.querySelector<HTMLButtonElement>("button.run-row")!;
    row.focus();
    list.set([node({})]);
    expect(list.el.querySelector("button.run-row")).toBe(row);
    list.set([node({ microUSD: 3_000_000 })]);
    expect((document.activeElement as HTMLElement).dataset.run).toBe("r1");
  });
});
