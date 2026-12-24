// SPDX-License-Identifier: Apache-2.0
// @vitest-environment jsdom
import { describe, expect, it } from "vitest";
import { ChatView } from "../src/chat";
import type { RoomEvent } from "../src/conn";
import { askedText, decisionText } from "../src/decision";
import { namePeople } from "../src/person";

const ev = (seq: number, type: string, payload: unknown, id = "agent:r1", role = "implementer"): RoomEvent => ({
  v: 1, id: String(seq), seq, roomId: "3kq7x2ma", runId: "r1", type, origin: "broker", ts: "2026-10-04T10:42:00Z", redactions: [],
  actor: { kind: id.split(":")[0], id, ...(role ? { role } : {}) }, payload });
const asked = (cls?: string) => ev(1, "approval_requested", { approvalId: "a1", callId: "c1", ...(cls ? { class: cls } : {}) });
const decided = (decision: string, id = "github:lea", reason?: string) => ev(2, "approval_decided", { approvalId: "a1", decision, reason }, id, "");

describe("a decision's sentence", () => {
  it.each([
    [decided("approved"), "forge.push", "@lea approved a push"],
    [decided("denied"), "forge.pr", "@lea denied a pull request action"],
    [decided("denied", "github:lea", "wrong branch"), "forge.push", "@lea denied a push: wrong branch"],
    [decided("approved", "human:me"), "forge.push", "You approved a push"],
    [decided("expired", "system:room-broker"), "mcp.write", "Nobody decided in time: a tool call that can write"],
    [decided("superseded", "system:room-broker"), "forge.push", "No longer needed: a push"],
    [decided("later"), "forge.push", "@lea decided a push: later"],
  ])("%#: names who, what and how", (d, cls, want) => {
    expect(decisionText(d, asked(cls), "human:me")).toBe(want);
  });
  it("says an action when the request is not on the page, or its class is unknown", () => {
    expect(decisionText(decided("approved"), undefined)).toBe("@lea approved an action");
    expect(decisionText(decided("approved"), asked("cloud.delete"))).toBe("@lea approved an action");
    expect(decisionText(decided("approved"), asked("constructor"))).toBe("@lea approved an action");
  });
  it("says who asks for what", () => {
    expect(askedText(asked("forge.push"))).toBe("The implementer asked for a push");
    expect(askedText(ev(1, "approval_requested", { class: "forge.push" }, "agent:r1", ""))).toBe("The agent asked for a push");
  });
});

describe("a decision in the transcript", () => {
  it("reads as a sentence, the event behind it, for a request and its answer", () => {
    const el = document.createElement("div");
    const v = new ChatView(el, 100);
    v.apply(asked("forge.push"));
    v.apply(decided("approved"));
    const rows = [...el.querySelectorAll<HTMLDetailsElement>("details.decision")];
    expect(rows.map((r) => r.querySelector(".decision-text")!.textContent)).toEqual(["The implementer asked for a push", "@lea approved a push"]);
    expect(rows[1].querySelector("summary time")?.getAttribute("datetime")).toBe("2026-10-04T10:42:00Z");
    expect(rows[1].open).toBe(false);
    expect(rows[1].querySelector("pre")!.textContent).toContain('"approvalId": "a1"');
    expect(rows.map((r) => r.dataset.seq)).toEqual(["1", "2"]);
  });
  it("names the person by the login the page learns later", () => {
    const el = document.createElement("div");
    new ChatView(el, 100).apply(decided("approved", "human:1234567890"));
    const line = el.querySelector(".decision-text")!;
    expect(line.querySelector(".sr-only")!.textContent).toBe("human:1234567890"); // whole, not in a tooltip only
    line.querySelector(".sr-only")!.remove();
    expect(line.textContent).toBe("1234… approved an action");
    namePeople(el, () => "lea");
    expect(line.textContent).toBe("@lea approved an action");
  });
  it("sets a reason as text", () => {
    const el = document.createElement("div");
    new ChatView(el, 100).apply(decided("denied", "github:lea", "<img src=x>"));
    expect(el.querySelector("img")).toBeNull();
    expect(el.querySelector(".decision-text")!.textContent).toBe("@lea denied an action: <img src=x>");
  });
});
