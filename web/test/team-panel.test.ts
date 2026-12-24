// SPDX-License-Identifier: Apache-2.0

import { afterEach, describe, expect, it, vi } from "vitest";
import type { RoomEvent, Snapshot } from "../src/conn";
import { mountRailPane } from "../src/railpane";
import { RoomState } from "../src/room-state";
import type { Summary } from "../src/summary";
import { mountTeamPanel } from "../src/team-panel";

type You = Snapshot["you"];
const shown = (e: Element) => !e.closest("[hidden]");
const you = (principal: string, role = "collaborator"): You => ({ principal, role, approver: false, driver: false, webUI: true });

function comment(seq: number, actorId: string, text: string, extra: Record<string, unknown> = {}): RoomEvent {
  return {
    v: 1,
    id: `ev-${seq}`,
    seq,
    roomId: "3kq7x2ma",
    actor: { kind: "human", id: actorId },
    type: "message",
    origin: "client",
    ts: `2026-12-19T12:00:${String(seq).padStart(2, "0")}Z`,
    redactions: [],
    payload: { kind: "team_comment", text, delivery: "none", via: "web", ...extra },
  };
}

function setup(o: {
  who?: You;
  dataClass?: string;
  sealed?: boolean;
  participants?: string[] | number;
  summary?: Summary;
} = {}) {
  const sent: Record<string, any>[] = [];
  const promoted: string[] = [];
  const counts: number[] = [];
  const fetched: { url: string; method: string }[] = [];
  const who = o.who ?? you("human:alice", "collaborator");
  const snap: Snapshot = {
    roomId: "3kq7x2ma",
    phase: o.sealed ? "Closed" : "Open",
    driver: "system:factory",
    driverEpoch: 1,
    dataClass: o.dataClass ?? "public",
    you: who,
    sealed: o.sealed,
  };
  const state = new RoomState("system:factory", 1);
  state.reset(snap, 0);
  const get = vi.fn(async (url: string, init?: RequestInit) => {
    fetched.push({ url: String(url), method: init?.method ?? "GET" });
    if (String(url).includes("/participants")) {
      if (typeof o.participants === "number") return new Response("", { status: o.participants });
      return new Response(JSON.stringify({ participants: o.participants ?? ["alice", "bob", "carol"] }), { status: 200 });
    }
    return new Response("", { status: 404 });
  }) as unknown as typeof fetch;

  const panel = mountTeamPanel({
    roomId: "3kq7x2ma",
    conn: { send: (f) => { sent.push(f); return true; } },
    state,
    you: () => who,
    snap: () => snap,
    summary: () => o.summary,
    get,
    onPromote: (text) => promoted.push(text),
    onCountChange: (n) => counts.push(n),
  });
  panel.setLive(true);
  panel.refresh();
  document.body.replaceChildren(panel.el);

  const textarea = panel.el.querySelector<HTMLTextAreaElement>('textarea[name="teamText"]')!;
  const sendBtn = panel.el.querySelector<HTMLButtonElement>('button[data-act="team_comment"]')!;
  return { panel, state, snap, who, sent, promoted, counts, fetched, textarea, sendBtn };
}

afterEach(() => { document.body.replaceChildren(); sessionStorage.clear(); });

describe("TeamPanel rendering", () => {
  it("renders team_comment with author (@login or you), optional via chip, safe mentions, and timestamp", () => {
    const t = setup({ who: you("human:alice", "collaborator") });
    t.state.setPresence([{ principal: "human:999999999999", login: "bob" }]);
    t.panel.refresh();
    t.panel.apply(comment(1, "human:alice", "Hey @bob and @carol-1, check `foo@bar.com` and `@code`!", { via: "web" }));
    t.panel.apply(comment(2, "human:999999999999", "Yes, 30s! <img src=x onerror=alert(1)>", { via: "slack" }));
    t.panel.apply(comment(3, "human:carol", "Posting from terminal", { via: "cli" }));

    const msgs = [...t.panel.el.querySelectorAll<HTMLElement>(".team-msg")];
    expect(msgs).toHaveLength(3);
    expect(msgs[0].querySelector(".team-author")?.textContent).toBe("you");
    expect(msgs[0].querySelector(".team-via")).toBeNull(); // web is local: no via chip
    expect([...msgs[0].querySelectorAll(".team-mention")].map((m) => m.textContent)).toEqual(["@bob", "@carol-1"]);
    expect(msgs[0].querySelector("code")?.textContent).toBe("foo@bar.com");
    expect(msgs[0].querySelector("time")?.getAttribute("datetime")).toBe("2026-12-19T12:00:01Z");

    expect(msgs[1].querySelector(".team-author")?.textContent).toBe("@bob");
    expect(msgs[1].querySelector(".team-via")?.textContent).toBe("via Slack");
    expect(msgs[1].querySelector("img")).toBeNull();
    expect(msgs[1].textContent).toContain("<img src=x onerror=alert(1)>");

    expect(msgs[2].querySelector(".team-author")?.textContent).toBe("carol");
    expect(msgs[2].querySelector(".team-via")?.textContent).toBe("via CLI");
    expect(t.counts.at(-1)).toBe(3);

    // Replay of the same seq is idempotent and does not duplicate.
    t.panel.apply(comment(2, "human:999999999999", "Yes, 30s! <img src=x onerror=alert(1)>", { via: "slack" }));
    expect(t.panel.el.querySelectorAll(".team-msg")).toHaveLength(3);
  });

  it("ignores non-team_comment events", () => {
    const t = setup();
    t.panel.apply({
      v: 1, id: "e1", seq: 1, roomId: "3kq7x2ma",
      actor: { kind: "human", id: "human:alice" }, type: "message", origin: "client",
      ts: "2026-12-19T12:00:01Z", redactions: [],
      payload: { kind: "chat", text: "agent steer", delivery: "steering" },
    });
    expect(t.panel.el.querySelectorAll(".team-msg")).toHaveLength(0);
    expect(t.panel.count()).toBe(0);
  });

  it("does not prefix 36-char UUIDs with @ and refreshes existing comment authors when presence arrives", () => {
    const uuid = "a1b2c3d4-e5f6-4a7b-8c9d-0e1f2a3b4c5d";
    const t = setup({ who: you("human:alice", "collaborator") });
    t.panel.apply(comment(1, `human:${uuid}`, "Initial comment before presence"));
    const authorBefore = t.panel.el.querySelector(".team-author")!.textContent!;
    expect(authorBefore.startsWith("@")).toBe(false);
    expect(authorBefore).toContain("…");

    // Presence resolves the UUID principal to @bob; refresh() updates the rendered comment in place.
    t.state.setPresence([{ principal: `human:${uuid}`, login: "bob" }]);
    t.panel.refresh();
    expect(t.panel.el.querySelector(".team-author")?.textContent).toBe("@bob");
  });

  it("matches backend mention boundaries: rejects trailing hyphen (@bob-) and double hyphens (@a--b)", () => {
    const t = setup();
    t.panel.apply(comment(1, "human:alice", "Valid @bob-1 and @carol. Invalid @bob- and @a--b and @dave--."));
    const mentions = [...t.panel.el.querySelectorAll(".team-mention")].map((m) => m.textContent);
    expect(mentions).toEqual(["@bob-1", "@carol"]);
  });

  it("preserves earlier DOM nodes on append and inserts out-of-order seqs in sorted order", () => {
    const t = setup();
    t.panel.apply(comment(2, "human:bob", "Second"));
    const secondNode = t.panel.el.querySelector<HTMLLIElement>('.team-msg[data-seq="2"]')!;
    t.panel.apply(comment(3, "human:bob", "Third"));
    expect(t.panel.el.querySelector<HTMLLIElement>('.team-msg[data-seq="2"]')).toBe(secondNode);

    t.panel.apply(comment(1, "human:bob", "First"));
    const seqs = [...t.panel.el.querySelectorAll<HTMLLIElement>(".team-msg")].map((li) => li.dataset.seq);
    expect(seqs).toEqual(["1", "2", "3"]);
    expect(t.panel.el.querySelector<HTMLLIElement>('.team-msg[data-seq="2"]')).toBe(secondNode);
  });

  it("shows Local only — private repository sync header when dataClass is not public", () => {
    const priv = setup({ dataClass: "internal" });
    const sync = priv.panel.el.querySelector<HTMLElement>(".team-sync")!;
    expect(sync.hidden).toBe(false);
    expect(sync.textContent).toBe("Local only — private repository");

    const pub = setup({ dataClass: "public" });
    expect(pub.panel.el.querySelector<HTMLElement>(".team-sync")!.hidden).toBe(true);
  });
});

describe("TeamPanel composer and permissions (D4, D5)", () => {
  it("is writable by Watcher+ when open, hidden when sealed, and sends team_comment", () => {
    const w = setup({ who: you("human:carol", "watcher") });
    expect(shown(w.textarea)).toBe(true);
    expect(shown(w.sendBtn)).toBe(true);
    expect(w.panel.el.querySelector(".four-eyes-notice")).toBeNull();
    // Accessible visible label matches aria-label.
    expect(w.textarea.getAttribute("aria-label")).toBe("Message the team");
    expect(w.textarea.closest("label")?.querySelector(".team-label")?.textContent).toBe("Message the team");

    w.textarea.value = "Looks good to me @alice";
    w.textarea.dispatchEvent(new Event("input", { bubbles: true }));
    w.sendBtn.click();
    expect(w.sent).toHaveLength(1);
    expect(w.sent[0]).toMatchObject({ type: "act", action: { kind: "team_comment", text: "Looks good to me @alice" } });
    expect(w.sendBtn.disabled).toBe(true);
    w.panel.onAck({ type: "ack", clientSeq: w.sent[0].clientSeq, seq: 5 });
    expect(w.textarea.value).toBe("");
    expect(w.sendBtn.disabled).toBe(false);

    // Sealed room hides composer.
    w.state.sealed = true;
    w.panel.refresh();
    expect(shown(w.textarea)).toBe(false);
    expect(shown(w.sendBtn)).toBe(false);
  });

  const type = (w: ReturnType<typeof setup>, text: string) => { w.textarea.value = text; w.textarea.dispatchEvent(new Event("input", { bubbles: true })); };
  const said = (w: ReturnType<typeof setup>) => w.sendBtn.closest(".team-actions")!.querySelector(".team-notice")!.textContent;

  it("says beside its Send why a comment was refused, keeps it, and stops saying so once it is edited", () => {
    const w = setup();
    type(w, "Ship it");
    w.sendBtn.click();
    w.panel.onAck({ type: "ack", clientSeq: w.sent[0].clientSeq, rejected: "bad_action" });
    expect(said(w)).toBe("The broker refused the comment: it is empty, over 16 KiB, or contains disallowed characters.");
    expect([w.textarea.value, w.sendBtn.disabled]).toEqual(["Ship it", false]);
    type(w, "Ship it.");
    expect(said(w)).toBe("");
  });
  it("says so when the connection drops before the answer", () => {
    const w = setup();
    type(w, "Ship it");
    w.sendBtn.click();
    w.panel.setLive(false);
    expect(said(w)).toBe("The connection dropped before the broker answered: check the log before retrying.");
    expect(w.textarea.value).toBe("Ship it");
  });
  it("keeps the draft through a reload, per room, until it is sent", () => {
    type(setup(), "Half a thou");
    const w = setup();
    expect(w.textarea.value).toBe("Half a thou");
    expect(sessionStorage.getItem("maku.draft.3kq7x2ma")).toBeNull(); // not the agent's box
    w.sendBtn.click();
    expect(setup().textarea.value).toBe("Half a thou"); // not sent until the broker says so
    w.panel.onAck({ type: "ack", clientSeq: w.sent[0].clientSeq, seq: 5 });
    expect(setup().textarea.value).toBe("");
  });

  it("shows Use as agent note ONLY for Collaborator+ on open rooms and calls onPromote without auto-sending", () => {
    const watcher = setup({ who: you("human:carol", "watcher") });
    watcher.panel.apply(comment(1, "human:bob", "Bump timeout to 30s"));
    expect([...watcher.panel.el.querySelectorAll<HTMLButtonElement>(".team-promote")].filter(shown)).toHaveLength(0);

    // Explicit allow-list: unknown/empty role cannot promote either.
    const unknown = setup({ who: you("human:guest", "guest") });
    unknown.panel.apply(comment(1, "human:bob", "Bump timeout to 30s"));
    expect([...unknown.panel.el.querySelectorAll<HTMLButtonElement>(".team-promote")].filter(shown)).toHaveLength(0);

    const owner = setup({ who: you("human:owner", "owner") });
    owner.panel.apply(comment(1, "human:bob", "Bump timeout to 30s"));
    expect([...owner.panel.el.querySelectorAll<HTMLButtonElement>(".team-promote")].filter(shown)).toHaveLength(1);

    const collab = setup({ who: you("human:alice", "collaborator") });
    collab.panel.apply(comment(1, "human:bob", "Bump timeout to 30s"));
    const promoteBtn = [...collab.panel.el.querySelectorAll<HTMLButtonElement>(".team-promote")].find(shown)!;
    expect(promoteBtn).toBeDefined();
    expect(promoteBtn.textContent).toBe("Use as agent note");
    promoteBtn.click();
    expect(collab.promoted).toEqual(["Bump timeout to 30s"]);
    expect(collab.sent).toHaveLength(0); // never auto-sends

    // Sealed room hides Use as agent note.
    collab.state.sealed = true;
    collab.panel.refresh();
    expect([...collab.panel.el.querySelectorAll<HTMLButtonElement>(".team-promote")].filter(shown)).toHaveLength(0);
  });
});

describe("TeamPanel @mention autocomplete", () => {
  it("lazily fetches /api/rooms/{id}/participants on open or @ input and inserts chosen @login", async () => {
    const t = setup({ participants: ["alice", "bob", "bobby"] });
    // Not fetched eagerly on mount.
    expect(t.fetched).toHaveLength(0);

    t.panel.onOpen();
    await vi.waitFor(() => expect(t.fetched).toHaveLength(1));
    expect(t.fetched[0]).toEqual({ url: "/api/rooms/3kq7x2ma/participants", method: "GET" });

    t.textarea.value = "Hey @bo";
    t.textarea.selectionStart = t.textarea.selectionEnd = t.textarea.value.length;
    t.textarea.dispatchEvent(new Event("input", { bubbles: true }));

    const list = t.panel.el.querySelector<HTMLElement>(".team-mentions")!;
    await vi.waitFor(() => expect(list.hidden).toBe(false));
    const items = [...list.querySelectorAll<HTMLElement>('[role="option"]')];
    expect(items.map((el) => el.textContent)).toEqual(["@bob", "@bobby"]);

    // Textarea keeps aria-controls and never carries invalid aria-expanded / aria-activedescendant.
    expect(t.textarea.getAttribute("aria-controls")).toBe(list.id);
    expect(t.textarea.hasAttribute("aria-expanded")).toBe(false);
    expect(t.textarea.hasAttribute("aria-activedescendant")).toBe(false);

    // Polite live region announces suggestion count and active option as the user navigates.
    const live = t.panel.el.querySelector<HTMLElement>('.team-mention-live[role="status"]')!;
    expect(live.textContent).toContain("2 suggestions");
    expect(live.textContent).toContain("@bob");
    t.textarea.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowDown", bubbles: true, cancelable: true }));
    expect(live.textContent).toContain("@bobby");
    expect(t.textarea.hasAttribute("aria-activedescendant")).toBe(false);

    // Escape stops propagation so a parent drawer never closes when dismissing autocomplete.
    let parentSawEscape = false;
    t.panel.el.addEventListener("keydown", (e) => { if (e.key === "Escape") parentSawEscape = true; });
    t.textarea.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true }));
    expect(list.hidden).toBe(true);
    expect(live.textContent).toBe("");
    expect(parentSawEscape).toBe(false);

    // Reopen and click to insert @bob with trailing space and hide the menu.
    t.textarea.dispatchEvent(new Event("input", { bubbles: true }));
    await vi.waitFor(() => expect(list.hidden).toBe(false));
    list.querySelectorAll<HTMLElement>('[role="option"]')[0].click();
    expect(t.textarea.value).toBe("Hey @bob ");
    expect(list.hidden).toBe(true);
    expect(live.textContent).toBe("");
  });

  it("tolerates 404 or empty participants gracefully", async () => {
    const t = setup({ participants: 404 });
    t.panel.onOpen();
    await vi.waitFor(() => expect(t.fetched).toHaveLength(1));
    t.textarea.value = "Hi @al";
    t.textarea.selectionStart = t.textarea.selectionEnd = t.textarea.value.length;
    t.textarea.dispatchEvent(new Event("input", { bubbles: true }));
    expect(t.panel.el.querySelector<HTMLElement>(".team-mentions")!.hidden).toBe(true);
  });
});

describe("RailPane Runs | Team tabs", () => {
  it("renders accessible Runs | Team (N) tabs, shows unread dot when Team comment arrives on Runs, and clears on open", () => {
    const teamEl = document.createElement("section");
    teamEl.textContent = "team content";
    let opened = 0;
    const pane = mountRailPane({
      select: () => {},
      team: { el: teamEl, onOpen: () => { opened++; } },
    });
    document.body.append(pane.body);
    pane.sync();

    const tabs = [...pane.rail.el.querySelectorAll<HTMLButtonElement>('[role="tab"]')];
    expect(tabs.map((t) => t.textContent?.trim())).toEqual(["Runs", "Team"]);
    expect(tabs[0].getAttribute("aria-selected")).toBe("true");
    expect(tabs[1].getAttribute("aria-selected")).toBe("false");
    expect(pane.activeTab()).toBe("runs");
    expect(shown(teamEl)).toBe(false);

    // Count updates tab label; live arrival while Runs is active shows unread dot.
    pane.setTeamCount(2);
    pane.markTeamUnread();
    expect(tabs[1].querySelector(".rail-tab-label")?.textContent).toBe("Team (2)");
    expect(tabs[1].querySelector<HTMLElement>(".rail-tab-unread")!.hidden).toBe(false);

    // Clicking Team opens panel, clears unread dot, and invokes onOpen.
    tabs[1].click();
    expect(pane.activeTab()).toBe("team");
    expect(tabs[0].getAttribute("aria-selected")).toBe("false");
    expect(tabs[1].getAttribute("aria-selected")).toBe("true");
    expect(shown(teamEl)).toBe(true);
    expect(tabs[1].querySelector<HTMLElement>(".rail-tab-unread")!.hidden).toBe(true);
    expect(opened).toBe(1);

    // Keyboard ArrowLeft returns to Runs.
    tabs[1].dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowLeft", bubbles: true }));
    expect(pane.activeTab()).toBe("runs");
    expect(document.activeElement).toBe(tabs[0]);
  });
});
