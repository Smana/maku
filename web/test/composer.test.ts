// SPDX-License-Identifier: Apache-2.0
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import type { RoomEvent, Snapshot } from "../src/conn";
import { maxMessageBytes, maxSteerBytes, messageSize, mountComposer, mountControls, rejection, takeoverNote } from "../src/controls";
import { RoomState } from "../src/room-state";

type You = Snapshot["you"];
const you = (principal: string, role = "owner"): You => ({ principal, role, approver: false, driver: false, webUI: true });
const shown = (e: Element) => !e.closest("[hidden]");

function setup(o: { who?: You; driver?: string; roomId?: string; storage?: Storage } = {}) {
  const sent: Record<string, any>[] = [];
  let open = true;
  const conn = { send: (f: Record<string, unknown>) => { if (!open) return false; sent.push(f); return true; } };
  const state = new RoomState(o.driver ?? "human:a", 4);
  const who = o.who ?? you("human:a");
  const dock = document.createElement("footer");
  // One page, one composer: the radios of two in one document would share a group.
  document.body.replaceChildren(dock);
  const composer = mountComposer(dock, conn, state, who, { roomId: o.roomId, storage: o.storage });
  composer.setLive(true);
  composer.refresh();
  const text = dock.querySelector<HTMLTextAreaElement>('[name="text"]')!;
  const send = dock.querySelector<HTMLButtonElement>('button[data-act="message"]')!;
  const type = (v: string) => { text.value = v; text.dispatchEvent(new Event("input", { bubbles: true })); };
  const ctrlEnter = () => text.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", ctrlKey: true, cancelable: true }));
  const pick = (value: string) => {
    const r = dock.querySelector<HTMLInputElement>(`input[name="delivery"][value="${value}"]`)!;
    r.checked = true;
    r.dispatchEvent(new Event("change", { bubbles: true }));
  };
  const q = (sel: string) => dock.querySelector<HTMLElement>(sel)!;
  return { sent, state, dock, composer, text, send, type, ctrlEnter, pick, q, drop: () => { open = false; composer.setLive(false); },
    reopen: () => { open = true; composer.setLive(true); } };
}

const event = (seq: number, type: string, actor: string, payload: unknown): RoomEvent => ({ v: 1, id: String(seq), seq, roomId: "3kq7x2ma",
  actor: { kind: actor.split(":")[0], id: actor }, type, origin: "client", ts: "2026-12-18T10:00:00Z", redactions: [], payload });
const steer = (seq: number, by: string, text = "stop editing that file") =>
  event(seq, "message", by, { kind: "chat", text, delivery: "steering", to: ["agent:r1"] });
const receipt = (seq: number, kind: string, ref: number, code?: number) =>
  event(seq, "state_changed", "agent:r1", { kind, ref, runId: "r1", ...(code ? { code } : {}) });

afterEach(() => { document.body.replaceChildren(); sessionStorage.clear(); });

describe("the delivery hints", () => {
  // Each hint states what really happens (internal/humanapi/startrun.go, internal/factory/reconciler,
  // internal/bridge/confirm.go): one line, visible, never a tooltip.
  it.each([
    ["queued", /^Added to the next run's brief, never a reviewer's\. It does not start a run\.$/],
    ["now", /^Reaches the running agent at its next step, without interrupting it\. A step waiting on an approval is rejected\.$/],
  ])("says what %s does when the viewer drives", (value, copy) => {
    const c = setup();
    c.state.apply(event(1, "participant", "system:room-broker", { principal: "agent:r1", change: "joined" }));
    c.composer.refresh();
    c.pick(value);
    const hint = c.q("#delivery-hint");
    expect(hint.textContent).toMatch(copy);
    expect(shown(hint)).toBe(true);
    expect(hint.title).toBe("");
  });

  it("explains Now (next step) without taking the token under a system driver", () => {
    const c = setup({ who: you("human:b", "collaborator"), driver: "system:factory" });
    c.state.apply(event(1, "participant", "system:room-broker", { principal: "agent:r1", change: "joined" }));
    c.composer.refresh();
    const hint = c.q("#delivery-hint");
    expect(hint.textContent).toBe("Reaches the running agent at its next step without taking the driver token.");
    expect(shown(hint)).toBe(true);
  });
});

describe("one message per Send", () => {
  it("waits for the ack: Send is busy and Ctrl+Enter is swallowed until it comes", () => {
    const c = setup();
    c.type("look at the flaky test");
    c.send.click();
    c.send.click(); // a double click
    c.ctrlEnter();
    expect(c.sent).toHaveLength(1);
    expect(c.send.disabled).toBe(true);
    expect(c.send.getAttribute("aria-busy")).toBe("true");
    expect(c.send.textContent).toBe("Sending…");
    c.composer.onAck({ type: "ack", clientSeq: c.sent[0].clientSeq + 100, seq: 9 }); // another act's ack
    expect(c.send.disabled).toBe(true);
    c.composer.onAck({ type: "ack", clientSeq: c.sent[0].clientSeq, seq: 9 });
    expect(c.send.disabled).toBe(false);
    expect(c.send.hasAttribute("aria-busy")).toBe(false);
    expect(c.send.textContent).toBe("Send");
  });

  it.each([
    ["a refusal", (c: ReturnType<typeof setup>) => c.composer.onAck({ type: "ack", clientSeq: c.sent[0].clientSeq, rejected: "rate_limited" })],
    ["a dropped connection", (c: ReturnType<typeof setup>) => { c.drop(); c.reopen(); }],
  ])("gives Send back after %s, the text kept", (_, answer) => {
    const c = setup();
    c.type("hello");
    c.send.click();
    answer(c);
    expect(c.send.disabled).toBe(false);
    expect(c.text.value).toBe("hello");
    c.send.click();
    expect(c.sent).toHaveLength(2);
  });

  it("does not wait on a send that never went out", () => {
    const c = setup();
    c.drop();
    c.type("hello");
    c.send.click();
    c.reopen();
    expect(c.send.disabled).toBe(false);
  });
});

describe("the draft", () => {
  it("keeps the draft per room for this tab, restores it, and forgets it once accepted", () => {
    const a = setup({ roomId: "3kq7x2ma", storage: sessionStorage });
    a.type("half a thought");
    const b = setup({ roomId: "3kq7x2ma", storage: sessionStorage }); // the page reloaded
    expect(b.text.value).toBe("half a thought");
    expect(setup({ roomId: "9zz9zz9z", storage: sessionStorage }).text.value).toBe(""); // another room's
    b.send.click();
    b.composer.onAck({ type: "ack", clientSeq: b.sent[0].clientSeq, rejected: "rate_limited" });
    expect(setup({ roomId: "3kq7x2ma", storage: sessionStorage }).text.value).toBe("half a thought"); // refused: kept
    b.send.click();
    b.composer.onAck({ type: "ack", clientSeq: b.sent[1].clientSeq, seq: 12 });
    expect(b.text.value).toBe("");
    expect(setup({ roomId: "3kq7x2ma", storage: sessionStorage }).text.value).toBe("");
  });

  it("keeps a draft typed while the last one was in flight", () => {
    const a = setup({ roomId: "3kq7x2ma", storage: sessionStorage });
    a.type("first");
    a.send.click();
    a.type("second, typed meanwhile");
    a.composer.onAck({ type: "ack", clientSeq: a.sent[0].clientSeq, seq: 12 });
    expect(setup({ roomId: "3kq7x2ma", storage: sessionStorage }).text.value).toBe("second, typed meanwhile");
  });

  it("works without storage: a refused or missing sessionStorage loses only the draft", () => {
    const broken = { getItem() { throw new Error("denied"); }, setItem() { throw new Error("denied"); }, removeItem() { throw new Error("denied"); } } as unknown as Storage;
    const c = setup({ roomId: "3kq7x2ma", storage: broken });
    c.type("still sends");
    c.send.click();
    expect(c.sent).toHaveLength(1);
  });
});

describe("the size limit", () => {
  it("counts UTF-8 bytes, as the broker does, and the frame the text escapes to", () => {
    expect(maxMessageBytes).toBe(16 << 10);
    expect(messageSize("a".repeat(maxMessageBytes))).toMatchObject({ bytes: maxMessageBytes, over: "" });
    expect(messageSize("é".repeat(maxMessageBytes / 2 + 1)).over).toBe("bytes"); // 2 bytes each
    expect(messageSize("日".repeat(6000)).over).toBe("bytes"); // 6,000 UTF-16 units, 18,000 bytes
    expect(messageSize("😀".repeat(4096))).toMatchObject({ bytes: maxMessageBytes, over: "" });
    // Within 16 KiB, but a control character escapes to six bytes: the frame passes 32 KiB.
    expect(messageSize("\u0001".repeat(6000)).over).toBe("frame");
  });

  it("shows a counter only near the limit, and refuses Send over it with words that say why", () => {
    const c = setup();
    const count = c.q(".composer-count");
    c.type("short");
    expect(count.hidden).toBe(true);
    c.type("a".repeat(maxMessageBytes - 1024));
    expect(count.hidden).toBe(false);
    expect(count.textContent).toBe("1.0 KiB left");
    expect(c.send.disabled).toBe(false);
    c.type("日".repeat(6000));
    expect(count.textContent).toBe("1.6 KiB over 16 KiB");
    expect(count.dataset.over).toBe("true");
    expect(c.send.disabled).toBe(true);
    expect(c.q("#delivery-notice").textContent).toBe("Too long to send: a message holds at most 16 KiB. Shorten it, or split it into two messages.");
    c.ctrlEnter();
    expect(c.sent).toHaveLength(0);
    c.type("a".repeat(maxMessageBytes - 3));
    expect(count.textContent).toBe("3 bytes left");
    expect(c.send.disabled).toBe(false);
    expect(c.q("#delivery-notice").textContent).toBe("");
    expect(c.text.getAttribute("aria-describedby")).toContain(count.id);
  });

  it("no longer cuts a paste at 16,384 characters: the counter says what is over", () => {
    const c = setup();
    expect(c.text.maxLength).toBeGreaterThanOrEqual(4 * maxMessageBytes);
  });
});

describe("the steering receipt", () => {
  it("tells the sender, in the dock, that a steer was not delivered and why", () => {
    const c = setup();
    c.composer.observe(steer(20, "human:a"), true);
    c.composer.observe(receipt(21, "undeliverable", 20, 422), true);
    const note = c.q(".steer-receipt");
    expect(shown(note)).toBe(true);
    expect(note.getAttribute("role")).toBe("status");
    expect(note.dataset.tone).toBe("error");
    expect(note.textContent).toBe("Your steer #20 was not delivered: the agent's harness refused it (HTTP 422). Queue it for the next run instead.");
  });

  it("confirms a delivered steer quietly", () => {
    const c = setup();
    c.composer.observe(steer(20, "human:a"), true);
    c.composer.observe(receipt(21, "delivered", 20), true);
    expect(c.q(".steer-receipt").textContent).toBe("Your steer #20 reached the agent.");
    expect(c.q(".steer-receipt").dataset.tone).toBe("ok");
  });

  it("says nothing of someone else's steer, of an interrupt, or of history the page replays", () => {
    const c = setup();
    c.composer.observe(steer(20, "human:b"), true);
    c.composer.observe(receipt(21, "undeliverable", 20, 400), true);
    c.composer.observe(event(22, "state_changed", "human:a", { kind: "interrupt", runId: "r1" }), true);
    c.composer.observe(receipt(23, "undeliverable", 22, 409), true);
    c.composer.observe(steer(24, "human:a"), false);
    c.composer.observe(receipt(25, "undeliverable", 24, 400), false);
    expect(c.q(".steer-receipt").textContent).toBe("");
    // A steer from before the page loaded still answers live.
    c.composer.observe(receipt(26, "undeliverable", 24), true);
    expect(c.q(".steer-receipt").textContent).toBe("Your steer #24 was not delivered: the agent's harness refused it. Queue it for the next run instead.");
  });
});

describe("the steer cue and the driver request", () => {
  function both(driver: string, who = you("human:b", "collaborator")) {
    const c = setup({ who, driver });
    c.state.apply(event(1, "participant", "system:room-broker", { principal: "agent:r1", change: "joined" }));
    const root = document.createElement("section");
    document.body.append(root);
    const sent: Record<string, any>[] = [];
    const ctl = mountControls(root, { send: (f) => { sent.push(f); return true; } }, c.state, who, () => {});
    ctl.refresh();
    c.composer.refresh();
    const request = [...root.querySelectorAll<HTMLButtonElement>('button[data-act="driver_request"]')].find(shown)!;
    return { ...c, root, ctl, request, acts: () => sent.map((f) => f.action) };
  }

  it("asks before taking the token from the factory, and points to Now (next step) first", () => {
    const c = both("system:factory");
    expect(c.q("#delivery-hint").textContent).toBe("Reaches the running agent at its next step without taking the driver token.");
    expect(c.q(".steer-cue").hidden).toBe(true);
    c.request.click();
    expect(c.acts()).toEqual([]); // the first press asks
    expect(c.request.textContent).toBe("Confirm: take the token now");
    const note = c.root.querySelector<HTMLElement>(".confirm-note")!;
    expect(shown(note)).toBe(true);
    expect(note.textContent).toBe("Now (next step) reaches the agent without the token: take it only to interrupt or drive the room. " +
      "The factory hands you the driver token at once, and its next run waits until you give the token back. " +
      "It returns to the factory if you are disconnected for 2 min or do not act for 15 min.");
    expect(c.request.getAttribute("aria-describedby")).toBe(note.id);
    expect(c.request.classList.contains("destructive")).toBe(false); // a takeover, not a loss
    c.request.click();
    expect(c.acts()).toEqual([{ kind: "driver_request" }]);
    expect(c.root.querySelector(".confirm-note")).toBeNull();
    expect(c.request.textContent).toBe("Request driver token");
  });

  it("asks a human holder at once and names them in the inline steer cue", () => {
    const c = both("human:a");
    expect(c.q(".steer-cue").textContent).toBe("a drives this room — your note queues for them to steer, or waits for the next run. Request the driver token under Session › Driver.");
    c.request.click();
    expect(c.acts()).toEqual([{ kind: "driver_request" }]);
    expect(c.root.querySelector(".confirm-note")).toBeNull();
  });

  it("puts the ask back when the token leaves the factory meanwhile", () => {
    const c = both("system:factory");
    c.request.click();
    c.state.apply(event(2, "driver", "system:room-broker", { from: "system:factory", to: "human:c", epoch: 5, reason: "requested" }));
    c.ctl.refresh();
    expect(c.request.textContent).toBe("Request driver token");
    c.request.click();
    expect(c.acts()).toEqual([{ kind: "driver_request" }]);
  });
});

describe("Now (next step) under a system holder", () => {
  // A collaborator in a running room the factory drives (internal/humanapi/acts.go steerNow).
  function steerable() {
    const c = setup({ who: you("human:b", "collaborator"), driver: "system:factory" });
    c.state.apply(event(1, "participant", "system:room-broker", { principal: "agent:r1", change: "joined" }));
    c.composer.refresh();
    return c;
  }

  it("uses the single Send button and Ctrl+Enter for both Now (next step) and Next run", () => {
    const c = steerable();
    expect(c.dock.querySelector('button[data-act="steer_now"]')).toBeNull();
    c.type("wrong file");
    c.send.click();
    c.send.click();
    c.ctrlEnter();
    expect(c.sent.map((f) => f.action)).toEqual([{ kind: "steer_now", text: "wrong file" }]);
    expect(c.send.textContent).toBe("Sending…");
    expect(c.send.getAttribute("aria-busy")).toBe("true");
    expect(c.send.disabled).toBe(true);
    c.composer.onAck({ type: "ack", clientSeq: c.sent[0].clientSeq, seq: 9, result: { result: "delivered", runId: "r1", ref: 8 } });
    expect(c.send.disabled).toBe(false);
    expect(c.send.textContent).toBe("Send");
    expect(c.text.value).toBe("");
    c.pick("queued");
    c.type("a note");
    c.ctrlEnter();
    expect(c.sent.at(-1)!.action).toEqual({ kind: "message", text: "a note", delivery: "queued" });
  });

  it.each([
    [{ result: "delivered", runId: "r1", ref: 8 }, "ok", "Your steer is on its way: the agent reads it at its next step."],
    [{ result: "queued", reason: "steer_cap", ref: 8 }, "queued", "Steer limit reached for this run (10): your note is queued for the next run instead."],
    [{ result: "queued", holder: "human:291847362183", ref: 8 }, "queued", "2918… drives this room now: your note is queued; they can steer it, or it waits for the next run."],
    [{ result: "queued", ref: 8 }, "queued", "The agent could not be steered just now: your note is queued for the next run."],
  ])("says what became of it in the one receipt: %o", (result, tone, words) => {
    const c = steerable();
    c.type("wrong file");
    c.send.click();
    c.composer.onAck({ type: "ack", clientSeq: c.sent[0].clientSeq, seq: 9, result });
    const receipt = c.q(".steer-receipt");
    expect(receipt.textContent).toBe(words);
    expect(receipt.dataset.tone).toBe(tone);
    expect(c.q("#delivery-notice").textContent).toBe("");
  });

  it("enforces 1 KiB in Now (next step) mode and lifts to 16 KiB when switching to Next run", () => {
    const c = steerable();
    c.type("é".repeat(maxSteerBytes / 2 - 10)); // 1,004 bytes
    expect(c.q(".composer-count").textContent).toBe("20 bytes left for Now (next step)");
    expect(c.send.disabled).toBe(false);
    c.type("é".repeat(maxSteerBytes / 2 + 1));
    expect(c.send.disabled).toBe(true);
    expect(c.q(".composer-count").textContent).toBe("2 bytes over 1 KiB");
    expect(c.q("#delivery-notice").textContent).toBe("Too long for Now (next step): it takes at most 1 KiB. Shorten it, or switch to Next run.");
    // Switching to Next run re-enables Send up to 16 KiB.
    c.pick("queued");
    expect(c.send.disabled).toBe(false);
    expect(c.q("#delivery-notice").textContent).toBe("");
    c.pick("now");
    expect(c.send.disabled).toBe(true);
    c.type("short");
    expect(c.send.disabled).toBe(false);
    expect(c.q("#delivery-notice").textContent).toBe("");
    expect(rejection("bad_action", "steer_now")).toMatch(/over 1 KiB/);
  });

  it("names no Now (next step) in the takeover note when no run is on", () => {
    expect(takeoverNote("system:factory")).toMatch(/^The factory hands you/);
    expect(takeoverNote("system:factory", true)).toMatch(/^Now \(next step\) reaches the agent without the token/);
  });

  it("prefills a steer link draft via prefillGuide and reports sent once acknowledged", () => {
    const c = steerable();
    let markedSent = 0;
    c.composer.prefillGuide("use the existing helper instead", () => { markedSent++; });
    expect(c.text.value).toBe("use the existing helper instead");
    expect(c.send.disabled).toBe(false);
    // A rejected send does not mark the draft sent.
    c.send.click();
    c.composer.onAck({ type: "ack", clientSeq: c.sent[0].clientSeq, rejected: "rate_limited" });
    expect(markedSent).toBe(0);
    // An acknowledged send marks the draft sent once.
    c.send.click();
    c.composer.onAck({ type: "ack", clientSeq: c.sent[1].clientSeq, seq: 9, result: { result: "delivered", runId: "r1", ref: 8 } });
    expect(markedSent).toBe(1);
    expect(c.text.value).toBe("");
    // A later send does not fire the callback again.
    c.type("follow up");
    c.send.click();
    c.composer.onAck({ type: "ack", clientSeq: c.sent[2].clientSeq, seq: 10, result: { result: "delivered", runId: "r1", ref: 9 } });
    expect(markedSent).toBe(1);
  });

  it("shows a steer notice when a draft link expired or is missing", () => {
    const c = steerable();
    c.composer.showSteerNotice("error", "This steer link expired after 10 minutes. Write your steer below.");
    const receipt = c.q(".steer-receipt");
    expect(shown(receipt)).toBe(true);
    expect(receipt.dataset.tone).toBe("error");
    expect(receipt.textContent).toMatch(/expired after 10 minutes/);
  });
});

describe("Send's rank", () => {
  it("is primary only while a run is on: a note for a later run is not the page's one act", () => {
    const c = setup();
    expect(c.send.classList.contains("primary")).toBe(false);
    c.state.apply(event(1, "participant", "system:room-broker", { principal: "agent:r1", change: "joined" }));
    c.composer.refresh();
    expect(c.send.classList.contains("primary")).toBe(true);
    c.state.apply(event(2, "participant", "system:room-broker", { principal: "agent:r1", change: "left" }));
    c.composer.refresh();
    expect(c.send.classList.contains("primary")).toBe(false);
  });
});

describe("the composer's one line of words", () => {
  it("puts the label, what the message will do and the key above the field, on one line", () => {
    const c = setup();
    const head = c.q("footer > .composer-head");
    expect([...head.children].map((e) => e.className)).toEqual(["composer-label", "hint", "hint keys"]);
    expect(head.nextElementSibling!.contains(c.text)).toBe(true);
    expect(c.dock.querySelector(".composer-row .hint:not(.steer-cue, .four-eyes-notice)")).toBeNull();
  });

  it("offers where to deliver only when there is a choice", () => {
    const c = setup();
    expect(shown(c.q("fieldset.delivery"))).toBe(false); // no run: Next run is the only one
    c.state.apply(event(1, "participant", "system:room-broker", { principal: "agent:r1", change: "joined" }));
    c.composer.refresh();
    expect(shown(c.q("fieldset.delivery"))).toBe(true);
    c.state.apply(event(2, "participant", "system:room-broker", { principal: "agent:r1", change: "left" }));
    c.composer.refresh();
    expect(shown(c.q("fieldset.delivery"))).toBe(false);
    c.type("for the next run");
    c.send.click();
    expect(c.sent[0].action).toMatchObject({ kind: "message", delivery: "queued" });
  });
});
