// SPDX-License-Identifier: Apache-2.0

import { afterEach, describe, expect, it } from "vitest";
import { ChatView } from "../src/chat";
import type { RoomEvent } from "../src/conn";
import { mountTranscriptView, readView, VIEW_KEY } from "../src/transcript-view";

const ev = (seq: number, type: string, payload: unknown, actor = { kind: "agent", id: "agent:ikely2yk", role: "implementer" }): RoomEvent => ({
  v: 1, id: `id${seq}`, seq, roomId: "3kq7x2ma", runId: "ikely2yk", actor,
  type, origin: "harness", ts: `2026-10-04T14:00:${String(seq).padStart(2, "0")}Z`, redactions: [], payload,
});

// A store that keeps what it is given, as localStorage does.
function memory(init: Record<string, string> = {}): Storage {
  const m = new Map(Object.entries(init));
  return {
    get length() { return m.size; }, clear: () => m.clear(), key: (i) => [...m.keys()][i] ?? null,
    getItem: (k) => m.get(k) ?? null, setItem: (k, v) => { m.set(k, String(v)); }, removeItem: (k) => { m.delete(k); },
  };
}

const mounted: { dispose(): void }[] = [];

function page(store = memory()) {
  const body = document.createElement("div");
  const chat = document.createElement("div");
  const toggle = mountTranscriptView(body, { store });
  mounted.push(toggle);
  body.append(toggle.el, chat);
  document.body.append(body);
  const v = new ChatView(chat, 5000);
  for (const e of [
    ev(1, "message", { kind: "progress", text: "Harness (implementer): the agent started working.", delivery: "none" }),
    ev(2, "message", { kind: "chat", text: "Reading.", delivery: "none" }),
    ev(3, "tool_call", { callId: "a", tool: "terminal", args: { command: "ls" } }),
    ev(4, "tool_result", { callId: "a", status: "ok", output: "", truncated: false, bytes: 0 }),
  ]) v.apply(e);
  const radio = (value: string) => toggle.el.querySelector<HTMLInputElement>(`input[value="${value}"]`)!;
  const open = () => chat.querySelector<HTMLDetailsElement>(".step-calls")!.open;
  const live = () => toggle.el.querySelector<HTMLElement>("[aria-live]")!.textContent;
  return { body, chat, toggle, store, radio, open, live };
}

const key = (target: EventTarget, k = "e", init: KeyboardEventInit = {}) =>
  target.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true, ...init }));

afterEach(() => {
  for (const t of mounted.splice(0)) t.dispose();
  document.body.replaceChildren();
});

describe("the transcript's view", () => {
  // The transcript's heading: an h2 in the page's outline, for assistive tech only, and the skip
  // link's target (tabindex -1: it takes the focus, never a Tab stop).
  it("heads the transcript with a visually hidden h2", () => {
    const { toggle } = page();
    const h = toggle.el.querySelector<HTMLElement>("h2")!;
    expect(h.textContent).toBe("Transcript");
    expect(h.classList.contains("sr-only")).toBe(true);
    expect(h.tabIndex).toBe(-1);
    expect(toggle.heading).toBe(h);
    expect(h.id).toMatch(/^transcript-title/);
  });
  it("reads Narrative unless the store says Activity, and a throwing store as Narrative", () => {
    expect(readView(memory())).toBe("narrative");
    expect(readView(memory({ [VIEW_KEY]: "activity" }))).toBe("activity");
    expect(readView(memory({ [VIEW_KEY]: "<b>" }))).toBe("narrative");
    const broken = { ...memory(), getItem: () => { throw new Error("private mode"); } } as Storage;
    expect(readView(broken)).toBe("narrative");
  });

  it("is a labelled segmented radio group, Narrative checked by default", () => {
    const p = page();
    const group = p.toggle.el.querySelector("fieldset")!;
    expect(group.querySelector("legend")?.textContent).toBe("Transcript view");
    expect([...group.querySelectorAll<HTMLInputElement>("input[type=radio]")].map((r) => [r.value, r.checked, r.getAttribute("aria-keyshortcuts")]))
      .toEqual([["narrative", true, "e"], ["activity", false, "e"]]);
    expect(p.body.dataset.view).toBe("narrative");
    expect(p.open()).toBe(false);
  });

  it("opens every step in Activity and stores the choice; Narrative folds them back", () => {
    const p = page();
    p.radio("activity").click();
    expect([p.body.dataset.view, p.open(), p.store.getItem(VIEW_KEY)]).toEqual(["activity", true, "activity"]);
    p.radio("narrative").click();
    expect([p.body.dataset.view, p.open(), p.store.getItem(VIEW_KEY)]).toEqual(["narrative", false, "narrative"]);
  });

  it("starts in the stored view", () => {
    const p = page(memory({ [VIEW_KEY]: "activity" }));
    expect([p.body.dataset.view, p.radio("activity").checked]).toEqual(["activity", true]);
  });

  it("toggles on e, announcing the new view politely", () => {
    const p = page();
    const status = p.toggle.el.querySelector<HTMLElement>("[aria-live]")!;
    expect([status.getAttribute("aria-live"), status.getAttribute("role")]).toEqual(["polite", "status"]);
    key(document.body);
    expect([p.body.dataset.view, p.radio("activity").checked, p.open()]).toEqual(["activity", true, true]);
    expect(p.live()).toBe("Activity view: every step open, with the room's plumbing");
    key(p.radio("activity")); // a radio holds focus, not text: e still toggles
    expect(p.body.dataset.view).toBe("narrative");
    expect(p.live()).toBe("Narrative view: one line per step");
  });

  it.each([
    ["a textarea", () => document.createElement("textarea")],
    ["a text input", () => document.createElement("input")],
    ["a select", () => document.createElement("select")],
    ["an editable element", () => Object.assign(document.createElement("div"), { contentEditable: "true" })],
  ])("ignores e typed in %s", (_n, make) => {
    const p = page();
    const field = document.body.appendChild(make());
    key(field);
    expect(p.body.dataset.view).toBe("narrative");
  });

  it("ignores e with a modifier, and stops listening once disposed", () => {
    const p = page();
    for (const m of [{ ctrlKey: true }, { metaKey: true }, { altKey: true }]) key(document.body, "e", m);
    key(document.body, "E");
    expect(p.body.dataset.view).toBe("narrative");
    p.toggle.dispose();
    key(document.body);
    expect(p.body.dataset.view).toBe("narrative");
  });
});
