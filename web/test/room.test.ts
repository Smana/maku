import { readFileSync } from "node:fs";
import { join } from "node:path";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Snapshot } from "../src/conn";
import type { NeedsPage } from "../src/api";
import type { Dashboard } from "../src/dashboards";
import { mountRoom } from "../src/room";
import { FakeSocket, popped } from "./fakes";

const theme = { mode: "light" as const, cycle: () => "light" as const };

const snapshot = (you: Partial<Snapshot["you"]> = {}): Snapshot => ({ roomId: "3kq7x2ma", phase: "Open", driver: "human:a",
  driverEpoch: 1, dataClass: "internal", you: { principal: "human:b", role: "collaborator", approver: false, driver: false, webUI: true, ...you } });

// A state frame whose run is live: its agent is present (RoomState.running).
const live = (you: Partial<Snapshot["you"]> = {}): Snapshot => ({ ...snapshot(you), runs: [{ id: "ikely2yk", role: "implementer", phase: "Running" }] });

const event = (seq: number, type: string, payload: unknown) => ({ type: "event", event: { v: 1, id: String(seq), seq,
  roomId: "3kq7x2ma", actor: { kind: "system", id: "system:room-broker" }, type, origin: "broker", ts: "2026-10-06T10:00:00Z",
  redactions: [], payload } });

// The room page with a fake broker: join opens the socket and answers its hello as
// the broker does, the state frame first, then the replay.
function page(get?: typeof fetch, dashboards?: () => Promise<Dashboard[]>) {
  const app = document.createElement("div");
  const sockets: FakeSocket[] = [];
  mountRoom(app, "3kq7x2ma", theme, { socket: (url) => { const s = new FakeSocket(url); sockets.push(s); return s; },
    random: () => 0, get, dashboards });
  const last = () => sockets[sockets.length - 1];
  const join = (s: Snapshot, throughSeq: number, ...replay: unknown[]) => {
    last().open();
    last().recv({ type: "state", throughSeq, snapshot: s });
    last().recv({ type: "sync", fromSeq: 1, throughSeq });
    for (const f of replay) last().recv(f);
  };
  // The phase: the status line's tooltip (the band says the phase itself when no status line does).
  const phase = () => app.querySelector(".run-status:not([hidden])")?.getAttribute("title")?.match(/^phase: ([^ ]+)/)?.[1];
  return { app, sockets, last, join, phase };
}

describe("the room page", () => {
  it("says above everything that a run is not sandboxed", () => {
    const p = page();
    p.join({ ...snapshot(), runs: [{ id: "ikely2yk", role: "implementer", phase: "Running", unsandboxed: true }] }, 0);
    const banner = p.app.querySelector<HTMLElement>(".banner-unsandboxed")!;
    expect(banner.hidden).toBe(false);
    expect(banner.getAttribute("role")).toBe("alert");
    expect(banner.textContent).toContain("Not sandboxed: run ikely2yk runs without gVisor (ALLOW_UNSANDBOXED=1)");
    const words = banner.firstChild;
    p.last().recv(agent(1, "message", { kind: "chat", text: "hello", delivery: "none" }));
    expect(banner.firstChild).toBe(words); // an alert written again is read aloud again
    const q = page();
    q.join(snapshot(), 0);
    expect(q.app.querySelector<HTMLElement>(".banner-unsandboxed")!.hidden).toBe(true);
    const f = event(1, "state_changed", { kind: "run_phase", phase: "Running", unsandboxed: true });
    q.last().recv({ ...f, event: { ...f.event, runId: "a2b3c4d5" } });
    expect(q.app.querySelector<HTMLElement>(".banner-unsandboxed")!.textContent).toContain("run a2b3c4d5");
  });

  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  // The templates load once, beside the summary; the rail's Links fill them with the room's ids.
  it("shows the configured dashboards in the rail's links, loaded once", async () => {
    const load = vi.fn(async () => [{ label: "Room metrics", url: "https://grafana.example.com/d/r/x?var-room={room}" }]);
    const p = page((async () => new Response("", { status: 503 })) as unknown as typeof fetch, load);
    p.join(snapshot(), 0);
    await vi.advanceTimersByTimeAsync(0);
    expect(p.app.querySelector<HTMLAnchorElement>(".rail .rail-links .link-dashboards a")?.href).toBe("https://grafana.example.com/d/r/x?var-room=3kq7x2ma");
    expect(p.app.querySelector(".page-header a[href^='https://grafana']")).toBeNull(); // one home: the header has none
    await vi.advanceTimersByTimeAsync(3000);
    expect(load).toHaveBeenCalledTimes(1);
  });

  const agent = (seq: number, type: string, payload: unknown, ts = "2026-10-06T10:00:00Z") => {
    const f = event(seq, type, payload);
    return { ...f, event: { ...f.event, ts, actor: { kind: "agent", id: "agent:ikely2yk", role: "implementer" }, origin: "bridge" } };
  };

  it("says what the agent does now, its age kept current every second", () => {
    vi.setSystemTime(Date.parse("2026-10-06T10:00:05Z"));
    const p = page();
    p.join(snapshot(), 0);
    expect(p.app.querySelector(".now")?.textContent).toBe("No run yet");
    p.last().recv(event(1, "participant", { principal: "agent:ikely2yk", change: "joined", role: "implementer" }));
    p.last().recv(agent(2, "tool_call", { callId: "c1", tool: "terminal", args: { command: "go test ./..." } }));
    expect(p.app.querySelector(".now")?.textContent).toBe("terminal go test ./... · running · just now");
    vi.advanceTimersByTime(63000);
    expect(p.app.querySelector(".now")?.textContent).toBe("terminal go test ./... · running · 1 min ago");
    p.last().recv(agent(3, "tool_result", { callId: "c1", status: "error", output: "FAIL" }));
    expect(p.app.querySelector(".now")?.textContent).toBe("terminal go test ./... · error · 1 min ago");
  });

  // Motion is evidence of life (liveness.ts): the band, the rail and the tail move only while the
  // socket is live, an agent runs and the log moved within two minutes; then the band says how long
  // the room has been quiet, and the tail stands still.
  it("moves only while the room is alive, and says when it went quiet", () => {
    vi.setSystemTime(Date.parse("2026-10-06T10:00:05Z"));
    const p = page();
    p.join(live(), 0);
    const band = () => p.app.querySelector<HTMLElement>(".strip-band")!;
    const body = () => p.app.querySelector<HTMLElement>(".room-body")!;
    const tail = () => p.app.querySelector<HTMLElement>(".live-tail")!;
    expect(band().dataset.pulse).toBe("off"); // no event yet: nothing says the run is alive
    p.last().recv(agent(1, "tool_call", { callId: "c1", tool: "terminal", args: { command: "go test ./..." } }));
    expect([band().dataset.pulse, body().dataset.pulse, tail().dataset.pulse]).toEqual(["on", "on", "on"]);
    expect(tail().textContent).toBe("implementer · running terminal go test ./... · 5 s");
    expect(tail().getAttribute("aria-hidden")).toBe("true");
    expect(tail().hidden).toBe(true); // the running call's own row ends the transcript: no second line
    expect(p.app.querySelector(".band-quiet")?.textContent).toBe("");
    vi.advanceTimersByTime(2 * 60_000);
    expect([band().dataset.pulse, body().dataset.pulse, tail().dataset.pulse]).toEqual(["off", "off", "off"]);
    expect(p.app.querySelector(".band-quiet")?.textContent).toBe("quiet for 2 min");
    expect(tail().textContent).toBe("implementer · quiet for 2 min");
    expect(tail().hidden).toBe(false);
    p.last().recv(agent(2, "tool_result", { callId: "c1", status: "ok", output: "" }, "2026-10-06T10:02:05Z"));
    expect(band().dataset.pulse).toBe("on");
    expect(p.app.querySelector(".band-quiet")?.textContent).toBe("");
    p.last().drop(1006); // the socket drops: still, whatever the log last said
    expect(band().dataset.pulse).toBe("off");
  });

  it("takes the Now line's click to its row and opens it", () => {
    const p = page();
    document.body.append(p.app); // the row is found in the page, as in a browser
    try {
      p.join(live(), 0);
      p.last().recv(agent(1, "tool_call", { callId: "c1", tool: "terminal", args: { command: "ls" } }));
      const row = p.app.querySelector<HTMLDetailsElement>('.view-chat details[data-seq="1"]')!;
      let scrolled = 0;
      row.scrollIntoView = () => { scrolled++; };
      expect(row.open).toBe(false);
      p.app.querySelector<HTMLButtonElement>(".now-link")!.click();
      expect(scrolled).toBe(1);
      expect(row.open).toBe(true);
      expect(document.activeElement).toBe(row); // the keyboard lands there too
      expect(row.tabIndex).toBe(-1);
    } finally { p.app.remove(); }
  });

  // Beyond "Skip to main content": the transcript and the message box, each a link the focus can
  // take from the top of the page; a click moves the focus without touching the URL's hash.
  it("skips to the transcript and to the message box", () => {
    const p = page();
    document.body.append(p.app);
    try {
      p.join(live(), 0);
      const links = [...document.body.querySelectorAll<HTMLAnchorElement>(":scope > a.skip-link:not([hidden])")];
      expect(links.map((a) => a.textContent)).toEqual(["Skip to main content", "Skip to the transcript", "Skip to the message box"]);
      expect(document.body.firstElementChild).toBe(links[0]);
      const before = location.hash;
      links[1].click();
      expect(document.activeElement?.textContent).toBe("Transcript");
      expect(links[1].getAttribute("href")).toBe(`#${document.activeElement!.id}`);
      links[2].click();
      expect(document.activeElement).toBe(p.app.querySelector(".composer textarea"));
      expect(location.hash).toBe(before);
      // A page mounted again keeps one of each.
      page().join(live(), 0);
      expect(document.body.querySelectorAll(":scope > a.skip-link:not([hidden])")).toHaveLength(3);
    } finally { p.app.remove(); document.body.querySelectorAll(".skip-link").forEach((a) => a.remove()); }
  });

  // The room's shortcuts (shortcuts.ts), each named on its control, none from a text field.
  describe("shortcuts", () => {
    const press = (target: EventTarget, key: string) => {
      const e = new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true });
      target.dispatchEvent(e);
      return e;
    };
    const mounted = () => {
      const p = page();
      document.body.append(p.app);
      p.join(live(), 0);
      p.last().recv(agent(1, "tool_call", { callId: "c1", tool: "terminal", args: { command: "ls" } }));
      return p;
    };
    afterEach(() => document.body.replaceChildren());

    it("names each key on its control", () => {
      const p = mounted();
      const keyed = (sel: string) => p.app.querySelector(sel)?.getAttribute("aria-keyshortcuts") ?? document.querySelector(sel)?.getAttribute("aria-keyshortcuts");
      expect(keyed(".now-link")).toBe("n");
      expect(keyed(".follow-toggle")).toBe("f");
      expect(keyed('.view-toggle input[value="activity"]')).toBe("e");
      expect(keyed(".composer textarea")).toBe("/");
      expect(keyed(".keys-button")).toBe("?");
    });

    it("n jumps to now: the band's row, opened and focused", () => {
      const p = mounted();
      const row = p.app.querySelector<HTMLDetailsElement>('.view-chat details[data-seq="1"]')!;
      row.scrollIntoView = () => {};
      expect(press(document.body, "n").defaultPrevented).toBe(true);
      expect(row.open).toBe(true);
      expect(document.activeElement).toBe(row);
    });

    it("rests the dock until the reader writes, and opens it on /", () => {
      const p = mounted();
      const dock = p.app.querySelector("footer.page-dock")!;
      expect(dock.hasAttribute("data-rest")).toBe(true);
      press(document.body, "/");
      expect(dock.hasAttribute("data-rest")).toBe(false);
    });

    it("f toggles Follow, / focuses the message box, ? opens the list", () => {
      const p = mounted();
      const follow = p.app.querySelector<HTMLButtonElement>(".follow-toggle")!;
      expect(follow.getAttribute("aria-pressed")).toBe("true");
      press(document.body, "f");
      expect(follow.getAttribute("aria-pressed")).toBe("false");
      const box = p.app.querySelector<HTMLTextAreaElement>(".composer textarea")!;
      expect(press(document.body, "/").defaultPrevented).toBe(true);
      expect(document.activeElement).toBe(box);
      // From the message box, every key types.
      for (const k of ["n", "f", "e", "[", "]", "/", "?"]) expect(press(box, k).defaultPrevented).toBe(false);
      expect(follow.getAttribute("aria-pressed")).toBe("false");
      press(document.body, "?");
      expect(document.querySelector<HTMLDialogElement>("dialog.keys-help")!.open).toBe(true);
    });
  });

  // U7: the Now link and the needs-you call link land on a visible row beside folded
  // plumbing, and a folded row's seq still resolves (its fold exposes the seqs it holds).
  it("takes the Now link and the call link to a visible row beside a folded group", () => {
    const p = page();
    document.body.append(p.app);
    try {
      p.join(live({ approver: true }), 0);
      p.last().recv(event(1, "turn", { turnId: "t1", phase: "started" }));
      p.last().recv(event(2, "state_changed", { kind: "harness_status", status: "running", previous: "idle" }));
      p.last().recv(agent(3, "tool_call", { callId: "c1", tool: "terminal", args: { command: "git push" } }));
      p.last().recv(event(4, "state_changed", { kind: "policy_decision", decision: "ask", callId: "c1" }));
      p.last().recv(event(5, "turn", { turnId: "t1", phase: "waiting" }));
      p.last().recv(event(6, "state_changed", { kind: "harness_status", status: "waiting_for_confirmation", previous: "running" }));
      p.last().recv(agent(7, "approval_requested", { approvalId: "ap1", callId: "c1", class: "forge.other",
        action: { command: "git push" }, expiresAt: "2026-10-06T11:00:00Z" }));
      const chat = p.app.querySelector<HTMLElement>(".view-chat")!;
      expect([...chat.querySelectorAll("details.fold")].map((f) => f.querySelector("summary")?.textContent)).toEqual(["turn t1 · 2 changes", "turn t1 · 2 changes"]);
      expect(chat.querySelector('details.fold [data-seq="5"]')).not.toBeNull();
      const row = chat.querySelector<HTMLDetailsElement>('details.tool[data-seq="3"]')!;
      expect(row.closest(".fold")).toBeNull();
      let scrolled = 0;
      row.scrollIntoView = () => { scrolled++; };
      p.app.querySelector<HTMLButtonElement>(".now-link")!.click();
      expect(row.open).toBe(true);
      row.open = false;
      const link = p.app.querySelector<HTMLAnchorElement>("a.approval-call")!;
      expect(link.hidden).toBe(false);
      expect(link.textContent).toBe("see the call #3");
      (document.activeElement as HTMLElement).blur();
      link.click();
      expect(row.open).toBe(true);
      expect(scrolled).toBe(2);
      expect(document.activeElement).toBe(row);
    } finally { p.app.remove(); }
  });

  it("names the viewer's own messages 'you', from the state frame", () => {
    const p = page();
    p.join(snapshot(), 0);
    const f = event(1, "message", { kind: "chat", text: "mine", delivery: "none" });
    p.last().recv({ ...f, event: { ...f.event, actor: { kind: "human", id: "human:b" } } });
    expect(p.app.querySelector(".view-chat .msg-head .who")?.textContent).toBe("you");
  });

  // The transcript is a log in the page's outline, whose own announcing is off: its live region
  // says new prose and other people's messages only, and never the replayed history.
  it("is a labelled log that announces only new messages, not the history", () => {
    const p = page();
    const said = (seq: number, text: string) => agent(seq, "message", { kind: "chat", text, delivery: "none" });
    p.join(live(), 2, said(1, "Old words."), agent(2, "tool_call", { callId: "a", tool: "terminal", args: {} }));
    const log = p.app.querySelector<HTMLElement>(".view-chat")!;
    expect(log.getAttribute("role")).toBe("log");
    expect(log.getAttribute("aria-live")).toBe("off");
    expect(document.getElementById(log.getAttribute("aria-labelledby")!)?.textContent ?? p.app.querySelector(`#${log.getAttribute("aria-labelledby")}`)?.textContent).toBe("Transcript");
    const region = p.app.querySelector<HTMLElement>(".transcript-live")!;
    expect(region.textContent).toBe("");
    p.last().recv(agent(3, "tool_call", { callId: "b", tool: "terminal", args: {} }));
    expect(region.textContent).toBe("");
    p.last().recv(said(4, "New words."));
    expect(region.textContent).toBe("implementer: New words.");
  });

  // Follow sits beside the view's toggle, on while a run is on; its chip waits at the transcript's foot.
  it("follows the tail while a run is on, its toggle beside the view's", () => {
    const p = page();
    p.join(snapshot(), 0);
    const toggle = p.app.querySelector<HTMLButtonElement>(".transcript-view .follow-toggle")!;
    expect(toggle.getAttribute("aria-pressed")).toBe("false");
    p.join(live(), 0);
    expect(toggle.getAttribute("aria-pressed")).toBe("true");
    const chip = p.app.querySelector<HTMLElement>(".room-body > .follow-dock")!;
    expect(chip.hidden).toBe(true);
  });

  // An idle room loads its history with Follow off: none of it is "new below". Only a row past the
  // first state frame's mark is, and a reconnect resends nothing the reader already had.
  it("counts no loaded history on the chip, only what lands after it", () => {
    const p = page();
    const said = (seq: number) => agent(seq, "message", { kind: "chat", text: `Words ${seq}.`, delivery: "none" });
    p.join(snapshot(), 3, said(1), said(2), said(3));
    vi.advanceTimersByTime(50);
    const chip = p.app.querySelector<HTMLElement>(".room-body > .follow-dock")!;
    expect(chip.hidden).toBe(true);
    p.last().recv(said(4));
    vi.advanceTimersByTime(50);
    expect([chip.hidden, chip.textContent]).toEqual([false, "1 new below"]);
    p.last().drop(1006);
    vi.advanceTimersByTime(30_000);
    p.last().open();
    p.last().recv({ type: "state", throughSeq: 5, snapshot: snapshot() });
    p.last().recv({ type: "sync", fromSeq: 5, throughSeq: 5 });
    p.last().recv(said(5)); // missed while away: new to this reader
    vi.advanceTimersByTime(50);
    expect(chip.textContent).toBe("2 new below");
  });

  // The page's outline under the h1: Needs you, Transcript, and the rail's Path, Run setup, Links.
  it("heads its regions in order", () => {
    const p = page();
    p.join(live(), 0);
    const heads = [...p.app.querySelectorAll("h1, h2")].map((h) => `${h.tagName} ${h.textContent}`);
    expect(heads[0]).toMatch(/^H1 /);
    // The needs panel's h2 says what waits ("Needs you", "Waiting for an approver").
    expect(p.app.querySelector("#needs-title")?.tagName).toBe("H2");
    expect(heads.slice(1, 6)).toEqual([`H2 ${p.app.querySelector("#needs-title")!.textContent}`, "H2 Transcript", "H2 Path", "H2 Run setup", "H2 Links"]);
  });

  // Review focus 2: the call row went at the cap; its result alone heads the Now line.
  it("shows a result whose call the page dropped, and its click finds nothing without throwing", () => {
    const p = page();
    p.join(live(), 0);
    p.last().recv(agent(1, "tool_result", { callId: "gone", status: "ok", output: "done\nmore" }));
    expect(p.app.querySelector(".now")?.textContent).toMatch(/^done · ok · /);
    expect(() => p.app.querySelector<HTMLButtonElement>(".now-link")!.click()).not.toThrow();
  });

  // Q2: once the run's agent leaves, the page says no run is on, names the last activity,
  // stops ageing the run and leaves only Next run active.
  it("says there is no run once the agent leaves, and falls back to Next run", () => {
    vi.setSystemTime(Date.parse("2026-10-06T10:00:05Z"));
    const p = page();
    p.join(snapshot({ principal: "human:a", role: "owner" }), 0); // human:a drives
    const now = () => p.app.querySelector<HTMLInputElement>('input[name="delivery"][value="now"]')!;
    const shown = () => !now().closest("label")!.hidden;
    p.last().recv(event(1, "message", { kind: "chat", text: "anyone?", delivery: "none" }));
    expect(p.app.querySelector(".now")?.textContent).toBe("No run yet"); // a human's message starts no run
    expect(shown()).toBe(false);
    p.last().recv(event(2, "participant", { principal: "agent:ikely2yk", change: "joined", role: "implementer" }));
    p.last().recv(agent(3, "message", { kind: "chat", text: "on it", delivery: "none" }));
    expect(p.app.querySelector(".now")?.textContent).toBe("on it · just now");
    expect([shown(), now().disabled, now().checked]).toEqual([true, false, true]);
    p.app.querySelector<HTMLTextAreaElement>('textarea[name="text"]')!.value = "watch the lock";
    p.last().recv(event(4, "participant", { principal: "agent:ikely2yk", change: "left" }));
    expect(p.app.querySelector(".now")?.textContent).toBe("Last: on it · just now");
    expect(p.app.querySelector(".now-hint")?.textContent).toBe("Start one under Session › Run");
    expect([shown(), now().disabled]).toEqual([false, false]);
    expect(p.app.querySelector<HTMLInputElement>('input[name="delivery"]:checked')?.value).toBe("queued");
    expect(p.app.querySelector("#delivery-notice")?.textContent).toMatch(/no run/i);
  });

  it("moves the focus to the needs-you panel from its pill", () => {
    const p = page();
    document.body.append(p.app);
    try {
      p.join(live({ approver: true }), 0);
      p.last().recv(agent(1, "approval_requested", { approvalId: "ap1", callId: "c1", class: "forge.other",
        action: { command: "git push" }, expiresAt: "2099-10-06T11:00:00Z" }));
      const panel = p.app.querySelector<HTMLElement>("section.needs")!;
      panel.scrollIntoView = () => {};
      p.app.querySelector<HTMLButtonElement>(".needs-pill")!.click();
      expect(document.activeElement).toBe(panel);
    } finally { p.app.remove(); }
  });

  // One owned timer per mounted room: a re-mount over the same app leaves the old one no tick.
  it("keeps one refresh timer per mounted page, across re-mounts", () => {
    const app = document.createElement("div");
    const mount = () => mountRoom(app, "3kq7x2ma", theme, { socket: (url) => new FakeSocket(url), random: () => 0,
      get: (async () => new Response("", { status: 503 })) as unknown as typeof fetch });
    mount();
    vi.advanceTimersByTime(1000);
    const one = vi.getTimerCount();
    for (let n = 0; n < 3; n++) mount();
    vi.advanceTimersByTime(1000);
    expect(vi.getTimerCount()).toBe(one);
    app.replaceChildren(); // the page left the app: its timer goes too
    vi.advanceTimersByTime(1000);
    expect(vi.getTimerCount()).toBe(one - 2); // and the wait for its first view
  });

  it("styles only the page chrome as a header: a message head is not sticky navy (U1)", () => {
    const p = page();
    p.join(snapshot(), 0);
    p.last().recv(event(1, "message", { kind: "chat", text: "hi", delivery: "none" }));
    expect(p.app.querySelector("header.page-header")).not.toBeNull();
    expect(p.app.querySelector("header.msg-head")?.classList.contains("page-header")).toBe(false);
  });

  it("mounts exactly one Maku brand ahead of the strip", () => {
    const p = page();
    p.join(snapshot(), 0);
    expect(p.app.querySelectorAll(".brand")).toHaveLength(1);
    expect(p.app.querySelector("header.page-header")?.firstElementChild?.classList.contains("brand")).toBe(true);
  });

  it("heads the page with the room's phase as the log moves it (R10)", () => {
    const p = page();
    p.join(snapshot(), 0);
    expect(p.app.querySelector("h1")?.textContent).toBe("Room 3kq7x2ma");
    expect(p.phase()).toBe("Open");
    p.last().recv(event(1, "state_changed", { kind: "room_phase", phase: "Closed", reason: "owner" }));
    expect(p.phase()).toBe("Closed");
  });

  // Every reader may fork (policy Fork): a chat row's "fork here" opens the panel at
  // that row's seq, a watcher's included, and its submit sends the fork act.
  it("forks from a chat row, as a watcher", () => {
    const p = page();
    p.join(snapshot({ role: "watcher" }), 0);
    p.last().recv(event(1, "message", { kind: "chat", text: "try uv?", delivery: "none" }));
    const panel = p.app.querySelector<HTMLElement>("section.fork")!;
    expect(panel.hidden).toBe(true);
    p.app.querySelector<HTMLButtonElement>(".fork-here")!.click();
    expect(panel.hidden).toBe(false);
    expect(panel.querySelector(".fork-at")?.textContent).toBe("fork at #1");
    panel.querySelector("form")!.dispatchEvent(new Event("submit", { cancelable: true }));
    expect(p.last().sent.at(-1)).toMatchObject({ type: "act", action: { kind: "fork", seq: 1 } });
  });

  // R10: an invite or a removal changes what the page may offer. No client
  // projection: the reconnect's state frame re-resolves you; the broker checks every act.
  it("re-syncs when a membership change past the mark names you", () => {
    const p = page();
    // A human's membership events are invites' role_changed (internal/humanapi/acts.go).
    p.join(snapshot(), 2, event(1, "participant", { principal: "human:b", change: "role_changed", role: "watcher" }),
      event(2, "participant", { principal: "human:b", change: "role_changed", role: "collaborator" }));
    expect(p.last().closed).toBe(false); // the state frame already holds what the replay resends
    p.last().recv(event(3, "participant", { principal: "human:c", change: "role_changed", role: "watcher" }));
    expect(p.last().closed).toBe(false); // someone else's
    p.last().recv(event(4, "participant", { principal: "human:b", change: "left" }));
    expect(p.sockets[0].closed).toBe(true);
    vi.advanceTimersByTime(500);
    expect(p.sockets).toHaveLength(2);
    p.last().open();
    expect(p.last().sent[0]).toMatchObject({ type: "hello", afterSeq: 4 });
  });

  // R11: a refused socket asks the room list. A room the list does not hold, whether
  // it does not exist or the caller cannot read it, gets one answer and no re-dial.
  // A room just created is often refused (roomctrl writes its log row afterwards) and
  // the list reads a replica's informer cache, which may lag the POST (review I2): the
  // page stops only after three absent answers in a row, each a backoff apart.
  const listed = (body: unknown) => Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve(body) });
  // The summary fetch is not a list call: it gets a 503 and is not counted.
  const noSummary = Promise.resolve({ ok: false, status: 503, json: () => Promise.resolve({}) });
  // The needs panel reads /api/needs beside the summary (needs.ts), and primary nav probes
  // /api/install: the scripts here answer them so a fake counts only the calls its test is about.
  const noNeeds = () => Promise.resolve(new Response(JSON.stringify({ apiVersion: "needs/v1", items: [] }), { status: 200 }));
  const isNeeds = (url: string) => String(url).startsWith("/api/needs");
  const isNav = (url: string) => /^\/api\/(install|routines|policy\/repositories)$/.test(String(url)) || /^\/api\/rooms\/[^/]+\/(rules|skills|capabilities)$/.test(String(url));
  const noNav = () => Promise.resolve(new Response("", { status: 404 }));
  const lists = (...script: string[][]) => {
    const calls: number[] = [];
    const get = ((url: string) => {
      if (url.includes("/summary")) return noSummary;
      if (isNeeds(url)) return noNeeds();
      if (isNav(url)) return noNav();
      calls.push(calls.length);
      return listed(script[Math.min(calls.length - 1, script.length - 1)].map((id) => ({ id })));
    }) as unknown as typeof fetch;
    return { get, calls };
  };
  const flush = async () => { for (let i = 0; i < 10; i++) await Promise.resolve(); };
  const gone = "No such roomIt does not exist, or you cannot read it.See the rooms you can read";

  it("stops on a room the list misses three refusals in a row, with one answer for both cases", async () => {
    const l = lists([], ["3kq7x2ma"], [], [], []);
    const p = page(l.get);
    const banner = () => p.app.querySelector<HTMLElement>(".banner")!;
    for (let n = 1; n <= 4; n++) { // absent, then listed (which starts the count over), then absent twice
      p.last().drop(1006);
      await flush();
      // Spec "No such room": the page says it is checking during the tries.
      expect(banner().textContent).toMatch(n === 2 ? /^Reconnecting/ : /^Checking the room…$/); // listed: the count starts over
      vi.advanceTimersByTime(30_000); // past any backoff: the re-dial continues
      expect(p.sockets).toHaveLength(n + 1);
      expect(p.app.querySelector("h1")).not.toBeNull();
    }
    p.last().drop(1006); // the third absent answer in a row
    await flush();
    expect(p.app.querySelector("main")?.textContent).toBe(gone);
    expect(p.app.querySelector("main a")?.getAttribute("href")).toBe("/");
    vi.advanceTimersByTime(60_000);
    expect(p.sockets).toHaveLength(5);
    expect(l.calls).toHaveLength(5);
  });

  // The last answer lands after the retry dialled: stop closes that socket too, and
  // its refusal asks the list nothing more.
  it("stops a re-dial already under way", async () => {
    let answer!: (r: unknown) => void;
    let asked = 0;
    const p = page(((url: string) => {
      if (url.includes("/summary")) return noSummary;
      if (isNeeds(url)) return noNeeds();
      if (isNav(url)) return noNav();
      asked++;
      return asked < 3 ? listed([]) : new Promise((r) => { answer = r; });
    }) as unknown as typeof fetch);
    for (let n = 0; n < 2; n++) {
      p.last().drop(1006);
      await flush();
      vi.advanceTimersByTime(30_000);
    }
    p.last().drop(1006);
    vi.advanceTimersByTime(30_000);
    expect(p.sockets).toHaveLength(4);
    answer(await listed([]));
    await flush();
    expect(p.sockets[3].closed).toBe(true);
    expect(asked).toBe(3);
    expect(p.app.querySelector("main")?.textContent).toBe(gone);
    vi.advanceTimersByTime(60_000);
    expect(p.sockets).toHaveLength(4);
  });

  // Review M3: an ack clears what an act said, never the lost token's notice, which
  // now sits beside the group it is about.
  it("keeps the lost token's notice past the ack of the give that lost it", () => {
    const p = page();
    p.join(live({ principal: "human:a", role: "owner" }), 0); // human:a drives a live run
    const notice = () => p.app.querySelector("footer .act-notice")!.textContent;
    const beside = () => p.app.querySelector("#delivery-notice")!.textContent;
    p.app.querySelector<HTMLInputElement>('[name="giveTo"]')!.value = "human:c";
    p.app.querySelector<HTMLButtonElement>('[data-act="driver_give"]')!.click();
    const give = p.last().sent.at(-1) as { clientSeq: number };
    p.last().recv(event(1, "driver", { from: "human:a", to: "human:c", epoch: 2, reason: "given" }));
    const handed = "You no longer hold the driver token: sending now queues your note for c.";
    expect(beside()).toBe(handed);
    p.last().recv({ type: "ack", clientSeq: give.clientSeq, seq: 1 });
    expect(beside()).toBe(handed);
    // A refusal is an act's own: the next accepted ack clears it, and only it.
    p.last().recv({ type: "ack", clientSeq: give.clientSeq + 1, rejected: "rate_limited" });
    expect(notice()).toMatch(/^Too many actions/);
    p.last().recv({ type: "ack", clientSeq: give.clientSeq + 2, seq: 2 });
    expect(notice()).toBe("");
    expect(beside()).toBe(handed);
  });

  // Re-review N2: a connection the broker accepted proves the room readable, so the
  // three-in-a-row count starts over.
  it("restarts the count of absent answers after a state frame", async () => {
    const l = lists([]);
    const p = page(l.get);
    const refuse = async () => {
      p.last().drop(1006);
      await flush();
      vi.advanceTimersByTime(30_000);
    };
    await refuse();
    await refuse(); // two absent answers
    p.join(snapshot(), 0); // the third dial is accepted
    p.last().drop(1006); // a drop after the open asks the list nothing
    vi.advanceTimersByTime(30_000);
    await refuse();
    await refuse();
    expect(p.app.querySelector("h1")).not.toBeNull();
    expect(p.sockets).toHaveLength(6);
    p.last().drop(1006); // the third in a row since the open
    await flush();
    expect(p.app.querySelector("main")?.textContent).toBe(gone);
    expect(l.calls).toHaveLength(5);
  });

  // Re-review N1: a send that went out supersedes every notice, the lost token's too;
  // only an ack is limited to clearing what an act said.
  it("clears the lost token's notice once the human sends", () => {
    const p = page();
    p.join(live({ principal: "human:a", role: "owner" }), 0); // human:a drives a live run
    const notice = () => p.app.querySelector("#delivery-notice")!.textContent;
    const text = p.app.querySelector<HTMLTextAreaElement>('textarea[name="text"]')!;
    const send = p.app.querySelector<HTMLButtonElement>('[data-act="message"]')!;
    p.last().recv(event(1, "driver", { from: "human:a", to: "human:c", epoch: 2, reason: "taken" }));
    const handed = "You no longer hold the driver token: sending now queues your note for c.";
    expect(notice()).toBe(handed);
    text.value = "for the driver, then";
    send.click();
    const msg = p.last().sent.at(-1) as { clientSeq: number; action: unknown };
    expect(msg.action).toEqual({ kind: "steer_now", text: "for the driver, then" });
    expect(notice()).toBe("");
    p.last().recv({ type: "ack", clientSeq: msg.clientSeq, seq: 2, result: { result: "queued", holder: "human:c", ref: 2 } });
    expect(notice()).toBe("");
  });

  it("announces its notices politely (R10)", () => {
    const p = page();
    p.join(snapshot(), 0);
    for (const notice of [p.app.querySelector("footer .act-notice")!, p.app.querySelector("#delivery-notice")!]) {
      expect([notice.getAttribute("role"), notice.getAttribute("aria-live")]).toEqual(["status", "polite"]);
    }
  });

  // The summary leads the page; the raw stream is collapsed and shares the one socket.
  // Only an event the summary folds refetches it: a busy run's chat and tool calls would
  // otherwise refetch the whole fold every second (R27).
  it("leads with the summary, refetched at most once a second on summary events, over the one socket", async () => {
    const sum = { apiVersion: "summary/v1", room: "3kq7x2ma", url: "u", status: { phase: "Open", run: null, budget: null, pr: null, issue: null, lastVerdict: null },
      needsYou: [], actions: [], notes: { untrusted: true, items: [{ at: "2026-10-06T10:00:00Z", run: "ikely2yk", text: "reading" }] }, cursor: "seq:0" };
    const calls: string[] = [];
    const get = vi.fn(async (url: string) => {
      calls.push(String(url));
      return isNeeds(url) ? noNeeds() : isNav(url) ? noNav() : new Response(JSON.stringify(sum), { status: 200 });
    }) as unknown as typeof fetch;
    // The summary's reads alone: the needs panel and nav probes read their own routes beside it.
    const summaryCalls = () => calls.filter((u) => !isNeeds(u) && !isNav(u)).length;
    const p = page(get);
    await vi.advanceTimersByTimeAsync(0);
    expect(summaryCalls()).toBe(1);
    // The run's setup sits in the rail; no claim note leads the transcript: the notes are its messages.
    expect(p.app.querySelector<HTMLElement>(".rail .rail-setup")!.hidden).toBe(false);
    expect(p.app.querySelector('[data-block="notes"]')).toBeNull();
    expect(p.app.querySelector<HTMLElement>("section.summary")!.hidden).toBe(true);
    expect(p.app.querySelector<HTMLDetailsElement>("details.raw-events")!.open).toBe(false);
    p.join(snapshot(), 0);
    p.last().recv(event(1, "message", { kind: "chat", text: "a", delivery: "none" }));
    p.last().recv(event(2, "tool_call", { callId: "c1", tool: "terminal", args: {} }));
    await vi.advanceTimersByTimeAsync(1000);
    expect(summaryCalls()).toBe(1);
    p.last().recv(event(3, "message", { kind: "progress", text: "planning", delivery: "none" }));
    p.last().recv(event(4, "state_changed", { kind: "task", phase: "Implementing" }));
    await vi.advanceTimersByTimeAsync(1000);
    expect(summaryCalls()).toBe(2);
    expect(p.sockets).toHaveLength(1);
  });

  it("shows the summary's error and keeps the stream when the fetch fails", async () => {
    const get = (async () => new Response("", { status: 503 })) as unknown as typeof fetch;
    const p = page(get);
    await vi.advanceTimersByTimeAsync(0);
    expect(p.app.querySelector(".summary")!.textContent).toMatch(/cannot be verified/);
    p.join(snapshot(), 0);
    p.last().recv(event(1, "message", { kind: "chat", text: "still here", delivery: "none" }));
    expect(p.app.querySelector(".view-chat")!.textContent).toContain("still here");
  });

  // Review focus 1: the strip needs no summary; the state frame alone heads the page.
  it("renders the strip from the state frame when the summary cannot be fetched", async () => {
    const p = page(() => Promise.resolve(new Response("", { status: 503 })));
    const panel = () => p.app.querySelector<HTMLElement>("section.needs")!;
    expect(panel().hidden).toBe(true); // before join: nothing has been read yet
    p.join(snapshot(), 0);
    await vi.runOnlyPendingTimersAsync();
    // The needs read failed too (this fake answers 503 to everything): the panel says so in one line
    // rather than staying silent, and its heading never claims "Needs you" over that line (fix round 1).
    expect(panel().hidden).toBe(false);
    expect(panel().querySelector("ul.needs-other li.needs-stale")?.textContent).toMatch(/needs list is unavailable/);
    expect(panel().querySelector("h2")?.textContent).toBe("Waiting for an approver");
    expect(p.app.querySelector("h1")?.textContent).toBe("Room 3kq7x2ma");
    expect(p.phase()).toBe("Open");
    expect(p.app.querySelector(".rail .setup-driver .workflow-value")?.textContent).toBe("a");
    expect(p.app.querySelector(".summary-error")?.textContent).toMatch(/unavailable/);
    p.last().recv(event(1, "message", { kind: "chat", text: "still flowing", delivery: "none" }));
    expect(p.app.querySelector(".view-chat")!.textContent).toContain("still flowing");
  });

  // R23: only the raw log is collapsed; chat and composer stay in view.
  it("keeps the chat and the composer visible with the raw events closed", () => {
    const p = page();
    p.join(snapshot(), 0);
    expect(p.app.querySelector<HTMLDetailsElement>("details.raw-events")!.open).toBe(false);
    expect(p.app.querySelector("details.raw-events .view-chat")).toBeNull();
    expect(p.app.querySelector("details.raw-events")!.contains(p.app.querySelector('textarea[name="text"]'))).toBe(false);
    expect(p.app.querySelector<HTMLElement>("section.controls")!.hidden).toBe(false);
    expect(p.app.querySelector<HTMLElement>("footer .composer")!.hidden).toBe(false);
  });

  it("keeps the Session toggle hidden until the first frame", () => {
    const p = page();
    expect(p.app.querySelector<HTMLElement>("details.session")!.hidden).toBe(true);
    p.join(snapshot({ principal: "human:a", role: "owner" }), 0);
    expect(p.app.querySelector<HTMLElement>("details.session")!.hidden).toBe(false);
  });

  it("puts Run and Driver behind a Session toggle in the dock, its line naming the driver and the run", () => {
    const p = page();
    p.join(snapshot({ principal: "human:a", role: "owner" }), 0); // human:a drives
    const session = p.app.querySelector<HTMLDetailsElement>("footer.page-dock > details.session")!;
    expect(session.open).toBe(false);
    expect(session.hidden).toBe(false);
    expect(session.querySelector("section.controls .group-run")).not.toBeNull();
    expect(session.querySelector("section.controls .group-driver")).not.toBeNull();
    expect(session.querySelector("summary")!.textContent).toBe("Session · you drive · no run");
    p.last().recv(event(1, "participant", { principal: "agent:ikely2yk", change: "joined", role: "implementer" }));
    expect(session.querySelector("summary")!.textContent).toBe("Session · you drive · a run is on");
    expect(session.nextElementSibling?.classList.contains("composer")).toBe(true);
  });

  it("opens on the draft this tab kept", () => {
    sessionStorage.setItem("maku.draft.3kq7x2ma", "half a thought");
    const p = page();
    p.join(snapshot({ role: "collaborator" }), 0);
    expect(p.app.querySelector("footer.page-dock")!.hasAttribute("data-rest")).toBe(false);
    sessionStorage.clear();
  });

  it("offers a skip link to what needs the reader only while a card does", () => {
    const p = page();
    document.body.append(p.app);
    try {
      const skip = () => document.body.querySelector<HTMLAnchorElement>('a.skip-link[href="#needs-title"]')!;
      const appr = { approvalId: "A1", callId: "c1", class: "forge.push", action: { command: "git push" }, expiresAt: "2099-01-01T00:00:00Z", seq: 1 };
      p.join(snapshot({ principal: "human:a", role: "owner", approver: true }), 0);
      expect(skip().hidden).toBe(true);
      p.last().recv(event(1, "approval_requested", appr));
      expect(skip().hidden).toBe(false);
      expect(skip().textContent).toBe("Skip to what needs you");
      expect(skip().previousElementSibling?.getAttribute("href")).toBe("#main"); // the first after main's
      skip().click();
      expect(document.activeElement).toBe(p.app.querySelector("section.needs"));
      p.last().recv(event(2, "approval_decided", { approvalId: "A1", decision: "approved", by: "human:a" }));
      expect(skip().hidden).toBe(true);
    } finally { p.app.remove(); document.body.querySelectorAll(".skip-link").forEach((a) => a.remove()); }
  });

  it("hides the Session toggle from a watcher, who has no controls", () => {
    const p = page();
    p.join(snapshot({ role: "watcher" }), 0);
    expect(p.app.querySelector<HTMLElement>("details.session")!.hidden).toBe(true);
  });

  it("shows a skeleton stream until the room is ready, then the whole page at once", async () => {
    const p = page();
    const skeleton = p.app.querySelector<HTMLElement>(".skeleton")!;
    expect(skeleton.hidden).toBe(false);
    expect(skeleton.querySelectorAll(".sk-msg")).toHaveLength(3);
    expect(skeleton.getAttribute("aria-hidden")).toBe("true");
    expect(p.app.dataset.loading).toBe("");
    p.join(snapshot(), 0);
    expect(skeleton.hidden).toBe(false); // the summary and the needs are still on their way
    await vi.advanceTimersByTimeAsync(0);
    expect(skeleton.hidden).toBe(true);
    expect(p.app.dataset.loading).toBeUndefined();
  });

  it("has a settled header when the page appears: no next step a card already holds", async () => {
    const recovery = { kind: "recovery", id: "agent-error", what: "The agent stopped", issue: 7, room: "3kq7x2ma" };
    const p = page((async (u: string) => {
      if (String(u).includes("/needs")) { await new Promise((r) => setTimeout(r, 300)); return Response.json({ apiVersion: "needs/v1", items: [recovery] }); }
      return String(u).endsWith("/summary") ? Response.json({ apiVersion: "summary/v1", room: "3kq7x2ma", url: "", needsYou: [], actions: [], notes: { untrusted: true, items: [] }, cursor: "seq:0",
        status: { phase: "Escalated", state: "waiting_for_human", next: "a maintainer decides", run: null, budget: null, pr: null, issue: null, lastVerdict: null } }) : new Response("", { status: 404 });
    }) as unknown as typeof fetch);
    const band = () => p.app.querySelector(".strip-band")!.textContent;
    let atReveal: string | null = null;
    const seen = new MutationObserver(() => { if (p.app.dataset.loading === undefined) atReveal ??= band(); });
    seen.observe(p.app, { attributes: true });
    p.join(snapshot(), 0);
    await vi.advanceTimersByTimeAsync(301);
    expect(p.app.dataset.loading).toBeUndefined();
    expect(atReveal).toContain("Needs you · 1");
    await vi.advanceTimersByTimeAsync(1500);
    expect(band()).toBe(atReveal);
    seen.disconnect();
  });
  it("waits two seconds at most for a slow summary, and never shows a page before its first frame", async () => {
    const p = page((() => new Promise(() => {})) as unknown as typeof fetch);
    await vi.advanceTimersByTimeAsync(5000);
    expect(p.app.dataset.loading).toBe(""); // no frame yet
    p.join(snapshot(), 0);
    await vi.advanceTimersByTimeAsync(1999);
    expect(p.app.dataset.loading).toBe("");
    await vi.advanceTimersByTimeAsync(1);
    expect(p.app.dataset.loading).toBeUndefined();
  });

  it("says how many events came before a log it opened at the tail, and loads them above it", async () => {
    const get = (async (path: string) => String(path).includes("/events?")
      ? new Response(JSON.stringify({ events: String(path).includes("after=0&") ? [event(1, "message", { kind: "chat", text: "first words", delivery: "none" }).event] : [] }))
      : new Response("", { status: 503 })) as unknown as typeof fetch;
    const p = page(get);
    p.last().open();
    p.last().recv({ type: "state", throughSeq: 3, snapshot: snapshot() });
    p.last().recv({ type: "sync", fromSeq: 2 });
    p.last().recv(event(2, "message", { kind: "chat", text: "later words", delivery: "none" }));
    const line = p.app.querySelector<HTMLElement>(".earlier-line")!;
    expect(line.textContent).toContain("1 earlier event not shown");
    line.querySelector("button")!.click();
    await vi.advanceTimersByTimeAsync(0);
    expect(line.hidden).toBe(true);
    const text = p.app.querySelector(".room-body main")!.textContent!;
    expect(text.indexOf("first words")).toBeGreaterThan(-1);
    expect(text.indexOf("first words")).toBeLessThan(text.indexOf("later words"));
  });
  it("shows a live room's log as soon as the page is up, and waits for an ended one's history", async () => {
    const p = page();
    const shows = () => p.app.querySelector<HTMLElement>(".room-body")!.dataset.show;
    const skeleton = p.app.querySelector<HTMLElement>(".skeleton")!;
    expect(shows()).toBe("wait");
    p.join(live(), 40);
    expect(shows()).toBe("log");
    const q = page();
    q.join(snapshot(), 40);
    await vi.advanceTimersByTimeAsync(2000);
    expect(q.app.dataset.loading).toBeUndefined(); // the header, the cards and the dock are up
    expect(q.app.querySelector<HTMLElement>(".skeleton")!.hidden).toBe(false); // the column is not chosen
    await vi.advanceTimersByTimeAsync(3000);
    expect(q.app.querySelector<HTMLElement>(".room-body")!.dataset.show).toBe("log");
    expect(q.app.querySelector<HTMLElement>(".skeleton")!.hidden).toBe(true);
    expect(skeleton.hidden).toBe(true);
  });
  // Follow is on while a run is: it would pull the page from the row a reload puts back (place.ts).
  it("puts Follow off when a reload returns a live room's reader to a row", async () => {
    sessionStorage.setItem("maku.place.3kq7x2ma", JSON.stringify({ seq: 2, into: 0 }));
    const nav = vi.spyOn(performance, "getEntriesByType").mockReturnValue([{ type: "reload" }] as unknown as PerformanceEntryList);
    try {
      const p = page();
      p.join(live(), 40);
      await vi.advanceTimersByTimeAsync(0);
      expect(p.app.querySelector(".follow-toggle")!.getAttribute("aria-pressed")).toBe("false");
    } finally { nav.mockRestore(); sessionStorage.clear(); }
  });

  // An ended room (ended.ts): the outcome and one row per run, the log folded, and every way into the
  // log opens it.
  describe("whose run has ended", () => {
    const flow = { nodes: [{ run: "ikely2yk", persona: "implementer", role: "implementer", round: 1, startedAt: "2026-10-06T10:00:00Z", endedAt: "2026-10-06T10:29:00Z",
      fromSeq: 1, toSeq: 3, outcome: "failed", tools: { ok: 1, failed: 0 } }] };
    const body = { apiVersion: "summary/v1", room: "3kq7x2ma", url: "", needsYou: [], actions: [], notes: { untrusted: true, items: [] }, cursor: "seq:3", flow,
      status: { phase: "Escalated", state: "waiting_for_human", reason: "the agent stopped on an error", run: null, budget: null, pr: null, issue: null, lastVerdict: null } };
    const open = async (phase = "Escalated") => {
      const p = page((async (u: string) => String(u).endsWith("/summary") ? Response.json({ ...body, status: { ...body.status, phase } }) : new Response("", { status: 404 })) as unknown as typeof fetch);
      p.join(snapshot(), 3);
      p.last().recv(agent(1, "message", { kind: "chat", text: "On it" }));
      p.last().recv(agent(2, "tool_call", { callId: "c1", tool: "terminal", args: { command: "go test" } }));
      p.last().recv(agent(3, "tool_result", { callId: "c1", status: "ok", output: "ok" }));
      await vi.advanceTimersByTimeAsync(0);
      return { ...p, column: p.app.querySelector<HTMLElement>(".room-body")! };
    };
    it("opens on its outcome, one row for the run, the log one press away", async () => {
      const p = await open();
      expect(p.column.dataset.show).toBe("outcome");
      expect(p.column.querySelector(".outcome dd")!.textContent).toBe("Stopped before opening a pull request");
      expect(p.column.querySelectorAll(".run-row")).toHaveLength(1);
      p.column.querySelector<HTMLButtonElement>(".log-toggle")!.click();
      expect(p.column.dataset.show).toBe("both");
    });
    it("opens the log for n, which has no line to go to, and says nothing of the history it holds", async () => {
      const p = await open();
      document.body.replaceChildren(p.app); // the keys answer only for a page in the document
      document.dispatchEvent(new KeyboardEvent("keydown", { key: "n", bubbles: true }));
      expect(p.column.dataset.show).toBe("both");
      const voice = p.app.querySelector(".transcript-live")!;
      expect(voice.textContent).toBe("");
      expect(voice.closest(".room-body")).toBeNull(); // outside what folds: opening the log moves no live region
      expect(p.column.querySelector('[role="log"]')!.getAttribute("aria-live")).toBe("off");
    });
    it("opens a run in the run view, and comes back to the folded log", async () => {
      const p = await open();
      p.column.querySelector<HTMLButtonElement>(".run-row")!.click();
      expect(p.column.hasAttribute("data-run")).toBe(true);
      expect(p.column.querySelector(".run-view")).not.toBeNull();
      await popped(() => p.column.querySelector<HTMLButtonElement>(".run-view-back")!.click());
      expect(p.column.hasAttribute("data-run")).toBe(false);
      expect(p.column.dataset.show).toBe("outcome");
    });
    it("folds the earlier events with the log, and lists what people said in them", async () => {
      const early = { ...event(1, "message", { kind: "chat", text: "Sort by status", delivery: "none" }).event, actor: { kind: "human", id: "github:lea" } };
      const p = page((async (u: string) => String(u).endsWith("/summary") ? Response.json(body)
        : String(u).includes("/events?") ? Response.json({ events: String(u).includes("after=0&") ? [early] : [] }) : new Response("", { status: 404 })) as unknown as typeof fetch);
      p.last().open();
      p.last().recv({ type: "state", throughSeq: 3, snapshot: snapshot() });
      p.last().recv({ type: "sync", fromSeq: 2 });
      p.last().recv(agent(2, "message", { kind: "chat", text: "On it" }));
      p.last().recv(agent(3, "message", { kind: "chat", text: "Done" }));
      await vi.advanceTimersByTimeAsync(0);
      const column = p.app.querySelector<HTMLElement>(".room-body")!;
      expect(column.dataset.show).toBe("outcome");
      expect(column.querySelector("main > .earlier")).not.toBeNull(); // in the folded part (app.css)
      expect(column.querySelector(".run-list-earlier")).not.toBeNull();
      column.querySelector<HTMLButtonElement>(".log-toggle")!.click();
      column.querySelector<HTMLButtonElement>('[data-act="load-earlier"]')!.click();
      await vi.advanceTimersByTimeAsync(0);
      expect(column.dataset.show).toBe("both");
      expect(column.querySelector(".run-list-earlier")).toBeNull();
      const said = column.querySelector<HTMLButtonElement>(".run-said")!;
      expect(said.textContent).toContain("@lea Sort by status");
      column.querySelector<HTMLButtonElement>(".log-toggle")!.click();
      expect(column.dataset.show).toBe("outcome");
      said.click(); // a message in the earlier block: the log opens on it
      expect(column.dataset.show).toBe("both");
      expect(column.querySelector('.earlier-events [data-seq="1"]')).not.toBeNull();
    });
    // Nothing has a place to scroll to while the page loads (data-loading).
    it("opens the run a link names once the page is up", async () => {
      history.replaceState(null, "", "#run=ikely2yk");
      const scroll = vi.spyOn(window, "scrollBy").mockImplementation(() => {});
      try {
        const p = page((async (u: string) => {
          if (String(u).endsWith("/needs?room=3kq7x2ma")) await new Promise((r) => setTimeout(r, 500));
          return String(u).endsWith("/summary") ? Response.json(body) : new Response("", { status: 404 });
        }) as unknown as typeof fetch);
        document.body.replaceChildren(p.app);
        const loadingAt: (string | undefined)[] = [];
        scroll.mockImplementation(() => { loadingAt.push(p.app.dataset.loading); });
        p.join(snapshot(), 3);
        for (const n of [1, 2, 3]) p.last().recv(agent(n, "message", { kind: "chat", text: "On it" }));
        await vi.advanceTimersByTimeAsync(3000);
        expect(p.app.querySelector(".run-view")).not.toBeNull();
        expect(loadingAt.length).toBeGreaterThan(0);
        expect(loadingAt.every((l) => l === undefined)).toBe(true);
        expect((document.activeElement as HTMLElement).className).toBe("run-view-back");
      } finally { scroll.mockRestore(); history.replaceState(null, "", location.pathname); }
    });
    it("shows the log at once when a new run starts", async () => {
      const p = await open();
      p.last().recv(event(4, "participant", { principal: "agent:n3wrun22", change: "joined", role: "implementer" }));
      expect(p.column.dataset.show).toBe("log");
    });
  });

  it("docks the composer at the bottom and disables Send while reconnecting or sealed", () => {
    const p = page();
    p.join(snapshot({ role: "collaborator" }), 0);
    const dock = p.app.querySelector("footer.page-dock")!;
    expect(dock.querySelector("textarea")).not.toBeNull();
    expect((dock.querySelector('button[data-act="message"]') as HTMLButtonElement).disabled).toBe(false);
    expect(p.app.querySelector<HTMLElement>(".banner")!.hidden).toBe(true);
    p.last().drop(1006);
    expect((dock.querySelector('button[data-act="message"]') as HTMLButtonElement).disabled).toBe(true);
    expect(p.app.querySelector(".banner")?.textContent).toMatch(/^Reconnecting in \d+ s: connection lost$/);
    expect(p.app.querySelector<HTMLElement>(".banner")!.hidden).toBe(false);
    expect(p.app.querySelector(".banner")!.previousElementSibling).toBe(p.app.querySelector("header.page-header"));
  });

  it("reads live in the dock, its event count on hover, and the protocol counters on the raw log", () => {
    const p = page();
    expect(p.app.querySelector("footer .status")?.textContent).toBe("connecting…");
    p.join(snapshot(), 0, event(1, "message", { kind: "chat", text: "a", delivery: "none" }), event(2, "message", { kind: "chat", text: "b", delivery: "none" }));
    expect(p.app.querySelector("footer .status")?.textContent).toBe("connected");
    expect(p.app.querySelector<HTMLElement>("footer .status")?.title).toBe("2 events");
    expect(p.app.querySelector("details.raw-events > summary")?.textContent).toBe("Raw events · seq 2 · gaps 0 · dups 0");
    expect(p.app.querySelector("header .header-actions nav.primary-nav")).not.toBeNull();
    expect(p.app.querySelector("header .header-actions .theme-toggle")).not.toBeNull(); // unified chrome in header
    expect(p.app.querySelector("footer .theme-toggle")).toBeNull();
    expect(p.app.querySelector("main#main")).not.toBeNull();
    expect(document.body.querySelector('a.skip-link[href="#main"]')).not.toBeNull();
  });

  // Review focus 5.
  it("keeps a steering draft and names the new driver when the token is lost (review focus 5)", () => {
    const p = page();
    p.join({ ...live({ role: "collaborator", driver: true }), driver: "human:b" }, 0);
    const dock = p.app.querySelector("footer.page-dock")!;
    const text = dock.querySelector("textarea") as HTMLTextAreaElement;
    const now = dock.querySelector('input[name="delivery"][value="now"]') as HTMLInputElement;
    text.value = "turn left";
    p.last().recv(event(1, "driver", { from: "human:b", to: "human:c", epoch: 2 }));
    expect(text.value).toBe("turn left");
    expect(now.closest("label")!.hidden).toBe(true);
    expect(now.getAttribute("aria-describedby")).toBe("delivery-notice delivery-hint");
    expect(dock.querySelector("#delivery-notice")?.textContent).toContain("your note for c.");
    expect(dock.querySelector<HTMLElement>(".steer-cue")?.textContent).toMatch(/^c drives this room/);
    expect((dock.querySelector('button[data-act="message"]') as HTMLButtonElement).disabled).toBe(false);
  });

  it("reads Closed by whom in the strip and hides the composer", () => {
    const p = page();
    p.join(snapshot({ role: "owner" }), 0);
    p.last().recv({ ...event(1, "state_changed", { kind: "room_phase", phase: "Closed", reason: "owner" }), event: { ...event(1, "state_changed", {}).event,
      actor: { kind: "human", id: "human:b" }, payload: { kind: "room_phase", phase: "Closed", reason: "owner" } } });
    expect(p.app.querySelector(".closed")?.textContent).toMatch(/^Closed .* by you$/);
    expect(p.app.querySelector("footer.page-dock textarea")!.closest("[hidden]")).not.toBeNull();
    expect(p.app.querySelector<HTMLElement>(".group-run")!.hidden).toBe(true);
    expect(p.app.querySelector<HTMLElement>(".group-driver")!.hidden).toBe(true);
  });

  // R24: the broker's link is <room>#<approvalId>; it lands on that approval's card.
  describe("the broker's approval link", () => {
    const requested = (seq: number, id: string) => event(seq, "approval_requested", { approvalId: id, callId: "c1", class: "forge.pr",
      action: {}, expiresAt: "2099-01-01T00:00:00Z" });
    afterEach(() => { location.hash = ""; });

    it("focuses the Approve button of the approval the hash names, once the page shows", async () => {
      location.hash = "#01M4A";
      const p = page();
      document.body.append(p.app);
      p.join(snapshot({ approver: true }), 0, requested(1, "01M4A"));
      await vi.advanceTimersByTimeAsync(0);
      expect(document.activeElement).toBe(p.app.querySelector("#approval-01M4A [data-act=approve]"));
      p.app.remove();
    });

    it("follows a later hashchange", () => {
      const p = page();
      document.body.append(p.app);
      p.join(snapshot({ approver: true }), 0, requested(1, "AAA"), requested(2, "BBB"));
      location.hash = "#BBB";
      window.dispatchEvent(new Event("hashchange"));
      expect(document.activeElement).toBe(p.app.querySelector("#approval-BBB [data-act=approve]"));
      p.app.remove();
    });

    // A watcher sees the panel read-only (spec D3): the link lands on the card itself, never on an act.
    it("focuses the card, which holds no act, for a non-approver", async () => {
      location.hash = "#01M4A";
      const p = page();
      document.body.append(p.app);
      expect(() => p.join(snapshot({ role: "watcher" }), 0, requested(1, "01M4A"))).not.toThrow();
      await vi.advanceTimersByTimeAsync(0);
      expect(p.app.querySelector("#approval-01M4A button")).toBeNull();
      expect(document.activeElement).toBe(p.app.querySelector("#approval-01M4A"));
      p.app.remove();
    });
  });

  // The rooms list's links (rooms-list.ts roomAct), wherever the card comes from and however late.
  describe("a rooms list link", () => {
    let items: object[];
    const get = (async (url: string) => new Response(JSON.stringify(url.startsWith("/api/needs") ? { apiVersion: "needs/v1", items } : {}),
      { status: url.startsWith("/api/needs") ? 200 : 404 })) as unknown as typeof fetch;
    const retry = { kind: "recovery", act: "retry", id: "x", what: "Retry it" };
    let p: ReturnType<typeof page>;
    const open = async () => {
      location.hash = "#needs-title";
      p = page(get);
      document.body.append(p.app);
      p.join(snapshot({ role: "owner" }), 0);
      await vi.advanceTimersByTimeAsync(2500);
    };
    const panel = () => p.app.querySelector<HTMLElement>("section.needs")!;
    beforeEach(() => { items = []; });
    afterEach(() => { p.app.remove(); location.hash = ""; });

    it("puts the reader on what needs them", async () => {
      items = [retry];
      await open();
      expect(document.activeElement).toBe(panel());
    });
    it("waits for a card that arrives late, and lands once", async () => {
      await open();
      expect(panel().contains(document.activeElement)).toBe(false);
      items = [retry];
      await vi.advanceTimersByTimeAsync(60_000);
      expect(document.activeElement).toBe(panel());
      panel().blur();
      await vi.advanceTimersByTimeAsync(5000);
      expect(document.activeElement).toBe(document.body);
    });
    it.each(["wheel", "touchmove", "keydown", "pointerdown"])("leaves a reader who moved first (%s) where they are", async (type) => {
      await open();
      document.body.dispatchEvent(new Event(type, { bubbles: true }));
      items = [retry];
      await vi.advanceTimersByTimeAsync(60_000);
      expect(panel().hidden).toBe(false);
      expect(document.activeElement).toBe(document.body);
    });
  });

  it("opens on a phone at what waits for the reader, and otherwise follows the log's tail", async () => {
    vi.stubGlobal("matchMedia", (q: string) => ({ matches: q.includes("max-width"), media: q, addEventListener() {}, removeEventListener() {} }));
    try {
      const pressed = async (needs: boolean) => {
        const p = page((async () => new Response("{}", { status: 404 })) as unknown as typeof fetch);
        document.body.append(p.app);
        p.join(live({ role: "owner", approver: true }), 0, ...(needs ? [event(1, "approval_requested", { approvalId: "01M4A", callId: "c1", class: "forge.pr", action: {}, expiresAt: "2099-01-01T00:00:00Z" })] : []));
        await vi.advanceTimersByTimeAsync(6000);
        const on = p.app.querySelector(".follow-toggle")!.getAttribute("aria-pressed");
        const strip = [...p.app.querySelector(".room-body")!.children].findIndex((e) => e.className === "rail-dots");
        expect(strip).toBeGreaterThan([...p.app.querySelector(".room-body")!.children].findIndex((e) => e.classList.contains("needs")));
        p.app.remove();
        return on;
      };
      expect([await pressed(true), await pressed(false)]).toEqual(["false", "true"]);
    } finally { vi.unstubAllGlobals(); }
  });

  it("offers the next waiting room once an act here is accepted, and not when it is refused", async () => {
    const get = (async (url: string) => new Response(JSON.stringify({ apiVersion: "needs/v1", items: url.includes("room=") ? [] : [{ kind: "merge", id: "n", what: "", room: "bbbbbbbb", issue: 949 }] }),
      { status: url.startsWith("/api/needs") ? 200 : 404 })) as unknown as typeof fetch;
    const p = page(get);
    document.body.append(p.app);
    p.join(snapshot({ role: "owner", approver: true }), 0, event(1, "approval_requested", { approvalId: "01M4A", callId: "c1", class: "forge.pr", action: {}, expiresAt: "2099-01-01T00:00:00Z" }));
    await vi.advanceTimersByTimeAsync(0);
    const next = p.app.querySelector<HTMLElement>(".next-room")!;
    const decide = async (answer: object) => {
      p.app.querySelector<HTMLButtonElement>('#approval-01M4A [data-act="approve"]')!.click();
      const act = p.last().sent.at(-1) as { clientSeq: number };
      p.last().recv({ type: "ack", clientSeq: act.clientSeq, ...answer });
      await vi.advanceTimersByTimeAsync(0);
    };
    await decide({ rejected: "rate_limited" });
    expect(next.hidden).toBe(true);
    await decide({ seq: 2 });
    expect(next.querySelector("a")?.getAttribute("href")).toBe("/r/bbbbbbbb#needs-title");
    p.app.remove();
  });

  describe("the needs-you panel", () => {
    const requested = (seq: number, id: string) => event(seq, "approval_requested", { approvalId: id, callId: "c1", class: "forge.pr",
      action: { command: "git push" }, expiresAt: "2099-01-01T00:00:00Z" });
    const pill = (p: ReturnType<typeof page>) => p.app.querySelector(".needs-pill")?.textContent;

    it("heads the lead, between the strip and the chat", () => {
      const p = page();
      p.join(snapshot({ role: "owner" }), 0, requested(1, "01M4A"));
      const panel = p.app.querySelector("section.needs")!;
      const body = panel.parentElement!;
      const kids = [...p.app.children];
      // Only the reconnecting banner, hidden while live, sits between the strip and the room body.
      expect(kids.indexOf(body)).toBe(kids.indexOf(p.app.querySelector("header")!) + 2);
      expect(kids[kids.indexOf(body) - 1].className).toBe("banner");
      expect([...body.children].indexOf(panel)).toBeLessThan([...body.children].indexOf(p.app.querySelector("main")!));
      expect(panel.querySelector("#approval-01M4A .approval-command")?.textContent).toBe("git push");
    });

    it("says another approver in the status line and a four-eyes note on the card of whoever prompted the turn", () => {
      const p = page();
      p.join({ ...snapshot({ principal: "human:b", approver: true }), fourEyes: true }, 0,
        event(1, "approval_requested", { approvalId: "01M4A", callId: "c1", class: "forge.pr", action: {}, expiresAt: "2099-01-01T00:00:00Z",
          prompters: ["human:b"] }));
      expect(p.app.querySelector(".run-status-words")?.textContent).toBe("Waiting for another approver");
      expect(p.app.querySelector(".approvals-banner")).toBeNull();
      expect(p.app.querySelector("#approval-01M4A .approval-status")?.textContent).toContain("you prompted this turn (four-eyes)");
      p.app.remove();
    });

    // The pill and the panel agree: approver OR owner decides (policy Decide).
    it("counts an approval in the pill for an owner who is no approver, and not for a collaborator", () => {
      const o = page();
      o.join(snapshot({ role: "owner", approver: false }), 0, requested(1, "01M4A"));
      expect(pill(o)).toBe("Needs you · 1");
      const c = page();
      c.join(snapshot({ role: "collaborator", approver: false }), 0, requested(1, "01M4A"));
      expect(pill(c)).toBeUndefined();
    });

    // Review focus 3: a decide that lost the race is refused already_decided; the card
    // leaves on the approval_decided event, with no dead button left behind.
    it("drops a card whose decide lost the race once the log decides it", () => {
      const p = page();
      p.join(snapshot({ approver: true }), 0, requested(1, "01M4A"));
      p.app.querySelector<HTMLButtonElement>("#approval-01M4A [data-act=approve]")!.click();
      const act = p.last().sent.at(-1) as { clientSeq: number; action: unknown };
      expect(act.action).toEqual({ kind: "decide", approvalId: "01M4A", decision: "approved" });
      p.last().recv({ type: "ack", clientSeq: act.clientSeq, rejected: "already_decided" });
      expect(p.app.querySelector("footer .act-notice")?.textContent).toBe("Another approver decided first.");
      p.last().recv(event(2, "approval_decided", { approvalId: "01M4A", decision: "denied" }));
      expect(p.app.querySelector("#approval-01M4A")).toBeNull();
      expect(p.app.querySelector("[data-act=approve]")).toBeNull();
      expect(p.app.querySelector<HTMLElement>("section.needs")!.hidden).toBe(true);
      expect(pill(p)).toBeUndefined();
    });
    // CD21: the page's list is the route's, for this room, through the page's own fetch — the same
    // list the CLI and the tools read.
    it("reads this room's list from the needs route", async () => {
      const urls: string[] = [];
      const listed: NeedsPage = { apiVersion: "needs/v1", cursor: "2026-11-04T19:10:00Z", items: [
        { kind: "merge", id: "77", room: "3kq7x2ma", what: "a maintainer merges PR #77", url: "https://github.com/o/r/pull/77",
          action: { kind: "merge", label: "open the pull request", url: "https://github.com/o/r/pull/77" } }] };
      const p = page((async (url: string) => {
        urls.push(url);
        return isNeeds(url) ? new Response(JSON.stringify(listed), { status: 200 }) : new Response("", { status: 503 });
      }) as unknown as typeof fetch);
      p.join(snapshot(), 0);
      await vi.advanceTimersByTimeAsync(0);
      expect(urls).toContain("/api/needs?room=3kq7x2ma");
      const panel = p.app.querySelector<HTMLElement>("section.needs")!;
      expect(panel.hidden).toBe(false);
      expect(panel.querySelector("ul.needs-other li a")?.getAttribute("href")).toBe("https://github.com/o/r/pull/77");
      // The strip's pill reads the panel's count, and the ticker refreshes it once a second.
      await vi.advanceTimersByTimeAsync(1000);
      expect(pill(p)).toBe("Needs you · 1");
    });
  });

  describe("summary refresh", () => {
    const sum = (phase: string, cursor: string) => ({ apiVersion: "summary/v1", room: "3kq7x2ma", url: "u",
      status: { phase, run: null, budget: null, pr: null, issue: null, lastVerdict: null, policy: { class: "review", mode: "unarmed", how: "a maintainer merges" } },
      needsYou: [], actions: [], notes: { untrusted: true, items: [{ at: "2026-10-06T10:00:00Z", run: "ikely2yk", text: "reading" }] }, cursor });
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    const tick = async () => { await vi.advanceTimersByTimeAsync(1000); };
    const note = (p: ReturnType<typeof page>, n: number) => p.last().recv(event(n, "message", { kind: "progress", text: "x", delivery: "none" }));

    it("keeps the blocks and adds an error line when a refresh fails", async () => {
      const replies = [() => ok(sum("Running", "seq:1")), () => new Response("", { status: 503 })];
      const p = page((async (url: string) => isNeeds(url) ? noNeeds() : isNav(url) ? noNav() : replies.shift()!()) as unknown as typeof fetch);
      await vi.advanceTimersByTimeAsync(0);
      p.join(snapshot(), 0);
      note(p, 1);
      await tick();
      expect(p.phase()).toBe("Running");
      const err = p.app.querySelector<HTMLElement>(".summary-error")!;
      expect(err.hidden).toBe(false);
      expect(err.textContent).toMatch(/cannot be verified/);
    });

    it("drops a response older than the one already rendered", async () => {
      const late: ((r: Response) => void)[] = [];
      const p = page(((url: string) => isNeeds(url) ? noNeeds() : isNav(url) ? noNav() : new Promise<Response>((r) => late.push(r))) as unknown as typeof fetch);
      p.join(snapshot(), 0);
      note(p, 1);
      await tick(); // request 2 is out beside request 1
      expect(late).toHaveLength(2);
      late[1](ok(sum("Newer", "seq:2")));
      await vi.advanceTimersByTimeAsync(0);
      late[0](ok(sum("Older", "seq:1")));
      await vi.advanceTimersByTimeAsync(0);
      expect(p.phase()).toBe("Newer");
    });

    // C1: the broker omits a PR's reviewers until someone reviews (omitempty).
    it("renders the broker's own golden summary", async () => {
      const { want } = JSON.parse(readFileSync(join(__dirname, "../../internal/summary/testdata/normal.json"), "utf8"));
      const p = page((async () => ok(want)) as unknown as typeof fetch);
      await vi.advanceTimersByTimeAsync(0);
      expect(p.app.querySelector(".page-header")?.textContent).toContain("#42");
      expect(p.app.querySelector(".rail .link-pr")?.textContent).toBe("PR #2239 ↗");
      expect(p.app.querySelector<HTMLElement>(".summary-error")!.hidden).toBe(true);
    });

    // The getter stands in for a render that fails once: the page says so, and the next refresh
    // renders the same summary instead of taking it as already shown.
    it("retries a summary whose render failed, and says it failed", async () => {
      let reads = 0;
      const body = { ...sum("Running", "seq:1") } as Record<string, unknown>;
      const status = body.status;
      Object.defineProperty(body, "status", { enumerable: true, get: () => {
        if (++reads === 2) throw new Error("render failed");
        return status;
      } });
      // Only the summary fails: the rail's other blocks read their own answers.
      const p = page((async (url: string) => ({ ok: true, status: 200, json: async () => (String(url).endsWith("/summary") ? body : {}) })) as unknown as typeof fetch);
      await vi.advanceTimersByTimeAsync(0);
      expect(p.app.querySelector('[data-block="policy"]')).toBeNull();
      expect(p.phase()).toBeUndefined();
      expect(p.app.querySelector<HTMLElement>(".summary-error")!.hidden).toBe(false);
      p.join(snapshot(), 0);
      note(p, 1);
      await tick();
      expect(p.phase()).toBe("Running");
      expect(p.app.querySelector('[data-block="policy"]')).not.toBeNull();
      expect(p.app.querySelector<HTMLElement>(".summary-error")!.hidden).toBe(true);
    });

    it("does not rebuild the blocks when the summary is unchanged", async () => {
      const p = page((async () => ok(sum("Running", "seq:1"))) as unknown as typeof fetch);
      await vi.advanceTimersByTimeAsync(0);
      const first = p.app.querySelector('[data-block="policy"]');
      p.join(snapshot(), 0);
      const h1 = p.app.querySelector("h1");
      note(p, 1);
      await tick();
      expect(p.app.querySelector('[data-block="policy"]')).toBe(first);
      expect(p.app.querySelector("h1")).toBe(h1); // nor the strip, whose PR link may hold the focus
    });
  });

  describe("the rail", () => {
    const node = (o: object) => ({ run: "r-i", persona: "implementer", role: "implementer", round: 1, fromSeq: 1, toSeq: 0,
      startedAt: "2026-10-06T10:00:00Z", tools: { ok: 0, failed: 0 }, ...o });
    const sumWith = (flow?: object) => ({ apiVersion: "summary/v1", room: "3kq7x2ma", url: "u",
      status: { phase: "Implementing", run: null, budget: null, pr: null, issue: null, lastVerdict: null },
      needsYou: [], actions: [], notes: { untrusted: true, items: [] }, cursor: "seq:0", ...(flow ? { flow } : {}) });
    const withFlow = async (flow?: object) => {
      const calls: string[] = [];
      const get = vi.fn(async (url: string) => {
        calls.push(url);
        return isNeeds(url) ? noNeeds() : isNav(url) ? noNav() : { ok: true, status: 200, json: async () => sumWith(flow) };
      }) as unknown as typeof fetch;
      const p = page(get);
      p.join(snapshot(), 0);
      await vi.advanceTimersByTimeAsync(0);
      // The summary's reads alone: the needs panel and nav probes read their own routes beside it.
      const summaryCalls = () => calls.filter((u) => !isNeeds(u) && !isNav(u)).length;
      return { p, summaryCalls };
    };
    const flow = { nodes: [node({})], ghosts: ["reviewer"] };

    it("the summary's queued notes reach the rail", async () => {
      const get = vi.fn(async (url: string) => isNeeds(url) ? noNeeds()
        : { ok: true, status: 200, json: async () => ({ ...sumWith(flow), queued: { untrusted: true, items: [{ ref: 7, author: "human:a", text: "x" }] } }) }) as unknown as typeof fetch;
      const q = page(get);
      q.join(snapshot(), 0);
      await vi.advanceTimersByTimeAsync(0);
      expect(q.app.querySelector(".rail-queued")!.textContent).toBe("1 queued → next run");
    });

    it("a summary with a flow shows the rail", async () => {
      const { p } = await withFlow(flow);
      expect(p.app.querySelector<HTMLElement>(".room-body.has-rail aside.rail")!.hidden).toBe(false);
      expect(p.app.querySelectorAll(".rail-dots .rail-dot")).toHaveLength(2);
    });

    it("a parent's family draws the coordination panel from the same frame", async () => {
      const coordination = { planVersion: 1, planHash: "abcdef0123", restrictedChildren: 0, edges: [],
        nodes: [{ id: "contract", kind: "child", childID: "contract", roles: ["implementer"], disabled: true, requiredConfirmation: "parent" }] };
      const { p } = await withFlow({ nodes: [], coordination });
      const panel = p.app.querySelector<HTMLElement>(".room-body .rail-coordination")!;
      expect(panel.hidden).toBe(false);
      expect(panel.querySelector('[data-node="contract"] [data-waiting]')).not.toBeNull();
      expect(p.app.querySelector(".rail-part, .rail-parent")).toBeNull();
    });

    it("a summary without a family hides the coordination panel", async () => {
      const { p } = await withFlow(flow);
      expect(p.app.querySelector<HTMLElement>(".rail-coordination")!.hidden).toBe(true);
    });

    it("a summary without a flow draws no path, the rail kept for the run setup", async () => {
      const { p } = await withFlow();
      expect(p.app.querySelector(".rail-path")!.childElementCount).toBe(0);
      expect(p.app.querySelector(".room-body.has-rail")).not.toBeNull();
      expect(p.app.querySelector<HTMLElement>("aside.rail")!.hidden).toBe(false);
      expect(p.app.querySelector<HTMLElement>("aside.rail .rail-setup")!.hidden).toBe(false);
    });

    it("the ticker ages the live node", async () => {
      vi.setSystemTime(Date.parse("2026-10-06T10:00:30Z"));
      const { p } = await withFlow(flow);
      const detail = () => p.app.querySelector(".rail-node[data-state=live] .rail-detail")!.textContent;
      const before = detail();
      await vi.advanceTimersByTimeAsync(60_000);
      expect(detail()).not.toBe(before);
    });

    it("a tool result counts live", async () => {
      const { p } = await withFlow(flow);
      const f = event(1, "tool_result", { status: "ok" });
      p.last().recv({ ...f, event: { ...f.event, runId: "r-i" } });
      p.app.querySelector(".rail-node[data-run=r-i] button")!.dispatchEvent(new FocusEvent("focus"));
      expect(p.app.querySelector(".rail-card")!.textContent).toContain("tool calls 1 ok");
    });

    it("a judge verdict refetches", async () => {
      const { p, summaryCalls } = await withFlow(flow);
      p.last().recv(event(1, "message", { kind: "judge_verdict", text: "x" }));
      await vi.advanceTimersByTimeAsync(1000);
      expect(summaryCalls()).toBe(2);
    });

    it("dots open the drawer", async () => {
      const { p } = await withFlow(flow);
      p.app.querySelector<HTMLElement>(".rail-dots")!.click();
      expect(p.app.querySelector("aside.rail")!.classList.contains("open")).toBe(true);
      p.app.querySelector<HTMLElement>(".rail-close")!.click();
      expect(p.app.querySelector("aside.rail")!.classList.contains("open")).toBe(false);
    });

    it("choosing a node closes the drawer", async () => {
      const { p } = await withFlow(flow);
      p.app.querySelector<HTMLElement>(".rail-dots")!.click();
      p.app.querySelector<HTMLElement>(".rail-node[data-run=r-i] button")!.click();
      expect(p.app.querySelector("aside.rail")!.classList.contains("open")).toBe(false);
      history.replaceState(null, "", "/");
    });

    it("Escape closes the drawer and returns to the dots", async () => {
      const { p } = await withFlow(flow);
      document.body.append(p.app);
      const dots = p.app.querySelector<HTMLElement>(".rail-dots")!;
      dots.hidden = false;
      dots.click();
      const rail = p.app.querySelector<HTMLElement>("aside.rail")!;
      rail.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
      expect(rail.classList.contains("open")).toBe(false);
      expect(document.activeElement).toBe(dots);
      p.app.remove();
    });

    it("a node opens its run's view from the room's log", async () => {
      const get = vi.fn(async (url: string) => new Response(JSON.stringify(url.includes("/events")
        ? { events: [event(1, "message", { text: "hi" }).event] } : sumWith(flow)), { status: 200 })) as unknown as typeof fetch;
      const p = page(get);
      p.join(snapshot(), 0);
      await vi.advanceTimersByTimeAsync(0);
      p.app.querySelector<HTMLElement>(".rail-node[data-run=r-i] button")!.click();
      await vi.advanceTimersByTimeAsync(0);
      expect(get).toHaveBeenCalledWith(expect.stringContaining("/api/rooms/3kq7x2ma/events?after=0&limit=500"), expect.anything());
      expect(p.app.querySelector("main .run-view .view-chat [data-seq='1']")).not.toBeNull();
      expect(p.app.querySelector(".rail-node[data-run=r-i] button")!.getAttribute("aria-pressed")).toBe("true");
      history.replaceState(null, "", "/");
    });

    it("a summary that arrives before the socket's tail does not count the tail twice", async () => {
      const summed = { ...sumWith({ nodes: [node({ tools: { ok: 2, failed: 0 } })] }), cursor: "seq:2" };
      const get = vi.fn(async () => new Response(JSON.stringify(summed), { status: 200 })) as unknown as typeof fetch;
      const p = page(get);
      document.body.append(p.app);
      try {
        await vi.advanceTimersByTimeAsync(0);
        p.join(snapshot(), 2);
        const toolResult = (seq: number) => {
          const f = agent(seq, "tool_result", { callId: "c", status: "ok" });
          return { ...f, event: { ...f.event, runId: "r-i" } };
        };
        p.last().recv(toolResult(1));
        p.last().recv(toolResult(2));
        p.app.querySelector<HTMLElement>(".rail-node[data-run=r-i] button")!.focus();
        const card = p.app.querySelector<HTMLElement>(".rail-card")!;
        expect(card.textContent).toContain("2 ok · 0 failed");
        p.last().recv(toolResult(3));
        expect(card.textContent).toContain("3 ok · 0 failed");
      } finally { p.app.remove(); }
    });

    describe("with a run view open", () => {
      const open = async () => {
        const get = vi.fn(async (url: string) => new Response(JSON.stringify(url.includes("/events") ? { events: [] } : sumWith(flow)), { status: 200 })) as unknown as typeof fetch;
        const p = page(get);
        document.body.append(p.app);
        p.join(live({ approver: true }), 0);
        await vi.advanceTimersByTimeAsync(0);
        p.last().recv(agent(1, "tool_call", { callId: "c1", tool: "terminal", args: { command: "git push" } }));
        p.last().recv(agent(2, "approval_requested", { approvalId: "ap1", callId: "c1", class: "forge.other",
          action: { command: "git push" }, expiresAt: "2026-10-06T11:00:00Z" }));
        const row = p.app.querySelector<HTMLDetailsElement>('main .view-chat details[data-seq="1"]')!;
        row.scrollIntoView = () => {};
        p.app.querySelector<HTMLElement>(".rail-node[data-run=r-i] button")!.click();
        await vi.advanceTimersByTimeAsync(0);
        expect(p.app.querySelector("main .run-view")).not.toBeNull();
        return { p, row };
      };

      it.each([
        ["the Now line", ".now-link"],
        ["the Needs-you call link", "a.approval-call"],
      ])("%s returns to All runs and lands on the row", async (_name, link) => {
        const { p, row } = await open();
        try {
          p.app.querySelector<HTMLElement>(link)!.click();
          expect(p.app.querySelector("main .run-view")).toBeNull();
          expect(p.app.querySelector<HTMLElement>("main .view-chat")!.closest("[hidden]")).toBeNull();
          expect(row.open).toBe(true);
          expect(document.activeElement).toBe(row);
          expect(location.hash).toBe("");
          expect(p.app.querySelector(".rail-node[data-run=r-i] button")!.getAttribute("aria-pressed")).toBe("false");
        } finally { p.app.remove(); history.replaceState(null, "", "/"); }
      });

      it("with no run view open, a call link leaves the page's hash alone", async () => {
        const { p } = await open();
        try {
          await popped(() => p.app.querySelector<HTMLElement>(".run-view-back")!.click());
          history.replaceState(null, "", "/#ap1");
          p.app.querySelector<HTMLElement>("a.approval-call")!.click();
          expect(location.hash).toBe("#ap1");
        } finally { p.app.remove(); history.replaceState(null, "", "/"); }
      });
    });

    it("the conversation keeps its place", async () => {
      const { p } = await withFlow(flow);
      const main = p.app.querySelector("main")!;
      expect(main.querySelector(".view-chat")).not.toBeNull();
      expect(main.querySelector("details.raw-events")).not.toBeNull();
      expect(main.parentElement!.classList.contains("room-body")).toBe(true);
    });
  });

  it("mounts one Stop button in the room header behind two-press confirm with discard checkbox", async () => {
    const app = document.createElement("div");
    const sockets: FakeSocket[] = [];
    const sum = {
      apiVersion: "summary/v1", room: "3kq7x2ma", url: "https://rooms.example/r/3kq7x2ma",
      status: { phase: "Implementing", run: null, budget: null, pr: null, issue: { number: 74, url: "https://github.com/o/r/issues/74" }, lastVerdict: null },
      needsYou: [], actions: [], notes: { untrusted: true, items: [] }, cursor: "seq:1",
    };
    const get = (async (url: string) => {
      if (String(url).includes("/summary")) return new Response(JSON.stringify(sum), { status: 200 });
      return new Response(JSON.stringify({ apiVersion: "needs/v1", items: [] }), { status: 200 });
    }) as unknown as typeof fetch;
    mountRoom(app, "3kq7x2ma", theme, {
      socket: (url) => { const s = new FakeSocket(url); sockets.push(s); return s; },
      random: () => 0, get, roomActs: ["answer", "stop"],
    });
    sockets[0].open();
    sockets[0].recv({ type: "state", throughSeq: 0, snapshot: snapshot({ role: "collaborator" }) });
    sockets[0].recv({ type: "sync", fromSeq: 1, throughSeq: 0 });
    await vi.advanceTimersByTimeAsync(0);
    const header = app.querySelector("header.page-header")!;
    const stop = header.querySelector<HTMLButtonElement>('button[data-act="stop_task"]')!;
    expect(stop.closest("[hidden]")).toBeNull();
    expect(stop.textContent).toBe("Stop");
    stop.click();
    const discard = header.querySelector<HTMLInputElement>('input[name="stopDiscard"]')!;
    expect(discard).not.toBeNull();
    discard.checked = true;
    stop.click();
    expect(sockets[0].sent.at(-1)).toMatchObject({ type: "act", action: { kind: "stop", discard: true } });
    // Owner fold no longer shows factory/stop label instruction.
    expect(app.querySelector(".group-room")?.textContent ?? "").not.toContain("factory/stop");
  });

  // WS12: today's retry, offered beside Stop while the task only waits for another issue.
  it("offers Start anyway beside Stop on a task that waits for another issue", async () => {
    const app = document.createElement("div");
    const sockets: FakeSocket[] = [];
    const sum = {
      apiVersion: "summary/v1", room: "3kq7x2ma", url: "https://rooms.example/r/3kq7x2ma",
      status: { phase: "Triaged", waitsFor: { issue: 12, why: "open" }, next: "nothing to do: it starts once #12 is merged. To start it anyway, a maintainer comments `/factory retry`", run: null, budget: null, pr: null, issue: { number: 13, url: "https://github.com/o/r/issues/13" }, lastVerdict: null } as Record<string, unknown>,
      needsYou: [], actions: [], notes: { untrusted: true, items: [] }, cursor: "seq:1",
    };
    const get = (async (url: string) => new Response(JSON.stringify(String(url).includes("/summary") ? sum : { apiVersion: "needs/v1", items: [] }), { status: 200 })) as unknown as typeof fetch;
    mountRoom(app, "3kq7x2ma", theme, { socket: (url) => { const s = new FakeSocket(url); sockets.push(s); return s; }, random: () => 0, get, roomActs: ["retry"] });
    const s = sockets[0];
    s.open();
    s.recv({ type: "state", throughSeq: 0, snapshot: snapshot({ role: "collaborator" }) });
    s.recv({ type: "sync", fromSeq: 1, throughSeq: 0 });
    await vi.advanceTimersByTimeAsync(0);
    const slot = app.querySelector<HTMLElement>(".band-stop")!;
    const start = slot.querySelector<HTMLButtonElement>('button[data-act="start_anyway"]')!;
    expect([start.textContent, !!start.closest("[hidden]")]).toEqual(["Start anyway", false]);
    expect(app.querySelector(".next-what")?.textContent).toBe("Nothing to do: it starts once #12 is merged"); // not the command the button does
    start.click();
    expect(slot.textContent).toContain("It starts now, without waiting for #12 or any other issue.");
    start.click();
    expect(s.sent.at(-1)).toMatchObject({ type: "act", action: { kind: "retry" } });
    expect(start.disabled).toBe(true);
    s.recv({ type: "ack", clientSeq: s.sent.at(-1)!.clientSeq as number, rejected: "not_maintainer" });
    await vi.advanceTimersByTimeAsync(0);
    expect([start.disabled, slot.textContent]).toEqual([false, expect.stringContaining("Only a maintainer of the repository, or whoever asked for the task")]);
    // It has started: nothing is left to start.
    sum.status = { ...sum.status, phase: "Queued", waitsFor: undefined };
    s.recv(event(1, "state_changed", { kind: "task", phase: "Queued" }));
    await vi.advanceTimersByTimeAsync(1000);
    expect(!!start.closest("[hidden]")).toBe(true);
  });

  it("offers Remember this once the broker says the viewer may teach, and posts the rule", async () => {
    const posts: { url: string; body: unknown }[] = [];
    const get = (async (url: string, init?: RequestInit) => {
      if (init?.method === "POST" && url === "/api/rules") {
        posts.push({ url, body: JSON.parse(String(init.body)) });
        return new Response(JSON.stringify({ status: "proposed", message: "Proposed in #57.", number: 57, url: "https://github.com/Smana/maku/pull/57" }), { status: 201 });
      }
      if (url === "/api/rooms/3kq7x2ma/rules") return new Response(JSON.stringify({ repository: "Smana/maku", canTeach: true }), { status: 200 });
      if (url.includes("/summary")) return noSummary;
      return isNeeds(url) ? noNeeds() : noNav();
    }) as unknown as typeof fetch;
    const p = page(get);
    document.body.append(p.app);
    try {
      p.join(snapshot(), 0);
      p.last().recv({ type: "event", event: { v: 1, id: "1", seq: 1, roomId: "3kq7x2ma", actor: { kind: "human", id: "human:b" }, type: "message", origin: "web",
        ts: "2026-12-01T10:00:00Z", redactions: [], payload: { kind: "chat", delivery: "steering", text: "Run task check." } } });
      await vi.advanceTimersByTimeAsync(0);
      p.app.querySelector<HTMLButtonElement>('button[data-act="remember"]')!.click();
      p.app.querySelector<HTMLButtonElement>('button[data-act="remember-confirm"]')!.click();
      await vi.advanceTimersByTimeAsync(0);
      expect(posts).toEqual([{ url: "/api/rules", body: { repository: "Smana/maku", text: "Run task check.", roomID: "3kq7x2ma", seq: 1 } }]);
      expect(p.app.querySelector(".remember-ack")?.textContent).toContain("Proposed in #57.");
    } finally {
      p.app.remove();
    }
  });

  it("shows Watching now presence strip when other viewers join, hides when only you are connected, and escapes logins", () => {
    const p = page();
    p.join(snapshot({ principal: "human:alice" }), 0);
    expect(p.app.querySelector(".chip-presence")).toBeNull();

    // Only `you` connected: hidden.
    p.last().recv({ type: "transient", presence: [{ principal: "human:alice", login: "alice" }] });
    expect(p.app.querySelector(".chip-presence")).toBeNull();

    // Another teammate joins: renders Watching now: you, @bob.
    p.last().recv({
      type: "transient",
      presence: [
        { principal: "human:alice", login: "alice" },
        { principal: "human:bob", login: "bob" },
      ],
    });
    expect(p.app.querySelector(".page-header .chip-presence")?.textContent).toBe("Watching now: you, @bob");

    // Untrusted login and unlinked principal fallback are rendered safely via textContent.
    p.last().recv({
      type: "transient",
      presence: [
        { principal: "human:alice", login: "alice" },
        { principal: "human:evil", login: "<img src=x onerror=alert(1)>" },
        { principal: "human:291847362183" },
      ],
    });
    expect(p.app.querySelector(".page-header .chip-presence")?.textContent).toBe("Watching now: you, @<img src=x onerror=alert(1)>, 2918…");
    expect(p.app.querySelector(".strip img")).toBeNull();

    // Teammates leave: back to only `you`, strip hides.
    p.last().recv({ type: "transient", presence: [{ principal: "human:alice", login: "alice" }] });
    expect(p.app.querySelector(".chip-presence")).toBeNull();

    // Disconnecting clears stale presence.
    p.last().recv({
      type: "transient",
      presence: [
        { principal: "human:alice", login: "alice" },
        { principal: "human:bob", login: "bob" },
      ],
    });
    expect(p.app.querySelector(".chip-presence")).not.toBeNull();
    p.last().drop(1006);
    expect(p.app.querySelector(".chip-presence")).toBeNull();
  });

  it("toggles Notify me / Notifying you in the room header via PUT and DELETE /api/subscriptions/room/{id}", async () => {
    const calls: { url: string; method: string; body?: string }[] = [];
    let failNext = false;
    const get = (async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      if (url === "/api/subscriptions/room/3kq7x2ma") {
        calls.push({ url, method, body: typeof init?.body === "string" ? init.body : undefined });
        if (failNext) return new Response("", { status: 503 });
        return method === "DELETE"
          ? new Response(null, { status: 204 })
          : new Response(JSON.stringify({ kind: "room", id: "3kq7x2ma", mode: "follow", updatedAt: "2026-12-19T12:00:00Z" }), { status: 200 });
      }
      return new Response("", { status: 404 });
    }) as typeof fetch;

    const p = page(get);
    p.join(snapshot(), 0);
    const btn = p.app.querySelector<HTMLButtonElement>('.page-header button[data-act="follow-room"]')!;
    expect(btn).not.toBeNull();
    expect([btn.textContent, btn.getAttribute("aria-pressed")]).toEqual(["Notify me", "false"]);

    // Click Follow -> PUT {"mode":"follow"}.
    btn.click();
    await vi.advanceTimersByTimeAsync(0);
    expect([btn.textContent, btn.getAttribute("aria-pressed")]).toEqual(["Notifying you", "true"]);
    expect(calls.at(-1)).toEqual({ url: "/api/subscriptions/room/3kq7x2ma", method: "PUT", body: '{"mode":"follow"}' });

    // Click Following -> DELETE.
    btn.click();
    await vi.advanceTimersByTimeAsync(0);
    expect([btn.textContent, btn.getAttribute("aria-pressed")]).toEqual(["Notify me", "false"]);
    expect(calls.at(-1)).toEqual({ url: "/api/subscriptions/room/3kq7x2ma", method: "DELETE", body: undefined });

    // Failure keeps previous state and surfaces the error in the act notice.
    failNext = true;
    btn.click();
    await vi.advanceTimersByTimeAsync(0);
    expect([btn.textContent, btn.getAttribute("aria-pressed")]).toEqual(["Notify me", "false"]);
    expect(p.app.querySelector(".act-notice")?.textContent).toMatch(/503/);

    // A snapshot carrying following: true initializes the button to Following.
    const q = page(get);
    q.join({ ...snapshot(), following: true }, 0);
    const qBtn = q.app.querySelector<HTMLButtonElement>('.page-header button[data-act="follow-room"]')!;
    expect([qBtn.textContent, qBtn.getAttribute("aria-pressed")]).toEqual(["Notifying you", "true"]);
  });

  it("renders By @login in the room header when snapshot.author is set, and omits it when absent", () => {
    const p = page();
    p.join(snapshot(), 0);
    expect(p.app.querySelector(".page-header .chip-author")).toBeNull();

    const q = page();
    q.join({ ...snapshot(), author: "alice" }, 0);
    expect(q.app.querySelector(".page-header .chip-author")?.textContent).toBe("By @alice");

    const evil = page();
    evil.join({ ...snapshot(), author: "<img src=x onerror=alert(1)>" }, 0);
    expect(evil.app.querySelector(".page-header .chip-author")?.textContent).toBe("By @<img src=x onerror=alert(1)>");
    expect(evil.app.querySelector(".strip img")).toBeNull();
  });

  it("mutes an inherited-project follow on room unfollow and re-follows cleanly", async () => {
    const calls: { url: string; method: string; body?: string }[] = [];
    const get = (async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      if (url === "/api/subscriptions/room/3kq7x2ma") {
        calls.push({ url, method, body: typeof init?.body === "string" ? init.body : undefined });
        return new Response(JSON.stringify({ kind: "room", id: "3kq7x2ma", mode: "ok" }), { status: 200 });
      }
      return new Response("", { status: 404 });
    }) as typeof fetch;

    const p = page(get);
    p.join({ ...snapshot(), following: true, followInherited: true }, 0);
    const btn = p.app.querySelector<HTMLButtonElement>('.page-header button[data-act="follow-room"]')!;
    expect([btn.textContent, btn.getAttribute("aria-pressed")]).toEqual(["Notifying you", "true"]);

    btn.click();
    await vi.advanceTimersByTimeAsync(0);
    expect([btn.textContent, btn.getAttribute("aria-pressed")]).toEqual(["Notify me", "false"]);
    expect(calls[0]).toEqual({ url: "/api/subscriptions/room/3kq7x2ma", method: "PUT", body: '{"mode":"mute"}' });

    btn.click();
    await vi.advanceTimersByTimeAsync(0);
    expect([btn.textContent, btn.getAttribute("aria-pressed")]).toEqual(["Notifying you", "true"]);
    expect(calls[1]).toEqual({ url: "/api/subscriptions/room/3kq7x2ma", method: "PUT", body: '{"mode":"follow"}' });
  });

  it("routes team_comment exclusively to the Team tab, marks mentions read on open, and promotes to Guide agent without auto-sending", async () => {
    const calls: { url: string; method: string }[] = [];
    const get = (async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      calls.push({ url, method });
      if (url === "/api/rooms/3kq7x2ma/mentions/read" && method === "POST") {
        return new Response(JSON.stringify({ read: 1 }), { status: 200 });
      }
      if (url === "/api/rooms/3kq7x2ma/participants") {
        return new Response(JSON.stringify({ participants: ["alice", "bob"] }), { status: 200 });
      }
      return new Response("", { status: 404 });
    }) as typeof fetch;

    const p = page(get);
    document.body.append(p.app);
    try {
      p.join(snapshot({ principal: "human:alice", role: "collaborator" }), 0);
      // Live team_comment arrives while Runs tab is active.
      p.last().recv({
        type: "event",
        event: {
          v: 1, id: "e1", seq: 1, roomId: "3kq7x2ma",
          actor: { kind: "human", id: "human:bob" },
          type: "message", origin: "client", ts: "2026-12-19T12:00:02Z",
          redactions: [],
          payload: { kind: "team_comment", text: "Hey @alice, bump timeout to 30s?", delivery: "none", via: "slack", mentions: ["alice"] },
        },
      });

      // Never rendered in the main agent transcript.
      expect(p.app.querySelector(".view-chat")?.textContent).not.toContain("bump timeout to 30s");
      // Team tab shows count (1) and unread dot; no mentions/read call yet.
      const teamTab = p.app.querySelector<HTMLButtonElement>('.rail-tab[data-tab="team"]')!;
      expect(teamTab.querySelector(".rail-tab-label")?.textContent).toBe("Team (1)");
      expect(teamTab.querySelector<HTMLElement>(".rail-tab-unread")!.hidden).toBe(false);
      expect(calls.some((c) => c.url.includes("/mentions/read"))).toBe(false);

      // Opening Team tab clears unread dot and calls POST /api/rooms/{id}/mentions/read + GET participants.
      teamTab.click();
      await vi.advanceTimersByTimeAsync(0);
      expect(teamTab.querySelector<HTMLElement>(".rail-tab-unread")!.hidden).toBe(true);
      expect(calls).toContainEqual({ url: "/api/rooms/3kq7x2ma/mentions/read", method: "POST" });
      expect(calls).toContainEqual({ url: "/api/rooms/3kq7x2ma/participants", method: "GET" });

      // Private repository room shows local-only sync line (snapshot() defaults dataClass: "internal").
      expect(p.app.querySelector(".team-sync")?.textContent).toBe("Local only — private repository");

      // Clicking "Use as agent note" prefills and focuses Guide agent textarea without auto-sending.
      const sentBefore = p.last().sent.length;
      const promoteBtn = p.app.querySelector<HTMLButtonElement>(".team-promote")!;
      expect(promoteBtn.textContent).toBe("Use as agent note");
      promoteBtn.click();
      const guideBox = p.app.querySelector<HTMLTextAreaElement>('footer .composer textarea[name="text"]')!;
      expect(guideBox.value).toBe("Hey @alice, bump timeout to 30s?");
      expect(document.activeElement).toBe(guideBox);
      expect(p.last().sent.length).toBe(sentBefore);
    } finally {
      p.app.remove();
    }
  });

  it("lets a Watcher post in Team while keeping Guide agent and Use as agent note hidden", () => {
    const p = page();
    p.join(snapshot({ principal: "human:carol", role: "watcher" }), 0);
    p.last().recv({
      type: "event",
      event: {
        v: 1, id: "e1", seq: 1, roomId: "3kq7x2ma",
        actor: { kind: "human", id: "human:bob" },
        type: "message", origin: "client", ts: "2026-12-19T12:00:01Z",
        redactions: [],
        payload: { kind: "team_comment", text: "Note from bob", delivery: "none", via: "web" },
      },
    });
    // Guide agent bar hidden for Watcher.
    expect(p.app.querySelector<HTMLElement>("footer .composer")!.hidden).toBe(true);
    // Open Team tab: Team composer visible, Use as agent note hidden.
    p.app.querySelector<HTMLButtonElement>('.rail-tab[data-tab="team"]')!.click();
    const teamBox = p.app.querySelector<HTMLTextAreaElement>('.team-composer textarea[name="teamText"]')!;
    expect(teamBox.closest("[hidden]")).toBeNull();
    expect(p.app.querySelector<HTMLButtonElement>(".team-promote")!.hidden).toBe(true);
    teamBox.value = "Looks good";
    teamBox.dispatchEvent(new Event("input", { bubbles: true }));
    p.app.querySelector<HTMLButtonElement>('button[data-act="team_comment"]')!.click();
    expect(p.last().sent.at(-1)).toMatchObject({ type: "act", action: { kind: "team_comment", text: "Looks good" } });
    p.last().recv({ type: "ack", clientSeq: (p.last().sent.at(-1) as { clientSeq: number }).clientSeq, rejected: "conflict" });
    expect(p.app.querySelector(".team-notice")!.textContent).toBe("The room changed at the same moment. Retry.");
    expect(p.app.querySelector(".act-notice")!.textContent).toBe(""); // said once, where it was sent
  });

  it("opens the Team tab automatically when landing on #team", async () => {
    location.hash = "#team";
    const calls: string[] = [];
    const get = (async (input: RequestInfo | URL) => {
      calls.push(String(input));
      return new Response(JSON.stringify({ read: 0, participants: [] }), { status: 200 });
    }) as typeof fetch;
    try {
      const p = page(get);
      p.join(snapshot(), 0);
      await vi.advanceTimersByTimeAsync(0);
      expect(p.app.querySelector('.rail-tab[data-tab="team"]')?.getAttribute("aria-selected")).toBe("true");
      expect(calls).toContain("/api/rooms/3kq7x2ma/mentions/read");
    } finally {
      location.hash = "";
    }
  });

  it("never lets team_comment overwrite the Now band or reset quiet agent liveness", async () => {
    const start = Date.parse("2026-12-19T12:00:00Z");
    vi.setSystemTime(start);
    const p = page();
    p.join(
      { ...snapshot({ principal: "human:alice", role: "collaborator" }), runs: [{ id: "r1", role: "implementer", phase: "Running" }] },
      0,
      {
        type: "event",
        event: {
          v: 1, id: "e1", seq: 1, roomId: "3kq7x2ma",
          actor: { kind: "agent", id: "agent:r1", role: "implementer" },
          type: "message", origin: "bridge", ts: new Date(start).toISOString(),
          redactions: [], payload: { kind: "chat", text: "running unit tests", delivery: "none" },
        },
      },
    );
    expect(p.app.querySelector(".strip-now")?.textContent).toContain("running unit tests");
    expect(p.app.querySelector<HTMLElement>(".room-body")!.dataset.pulse).toBe("on");

    // Advance past QUIET_AFTER_MS (2 min): pulse turns off and strip band says "quiet for".
    vi.advanceTimersByTime(3 * 60_000);
    expect(p.app.querySelector<HTMLElement>(".room-body")!.dataset.pulse).toBe("off");
    expect(p.app.querySelector(".strip-band")?.textContent).toContain("quiet for");

    // A live team_comment arrives: must NOT overwrite Now band or revive pulse.
    p.last().recv({
      type: "event",
      event: {
        v: 1, id: "e2", seq: 2, roomId: "3kq7x2ma",
        actor: { kind: "human", id: "human:bob" },
        type: "message", origin: "client", ts: new Date(Date.now()).toISOString(),
        redactions: [], payload: { kind: "team_comment", text: "chatting in team", delivery: "none", via: "web" },
      },
    });
    expect(p.app.querySelector(".strip-now")?.textContent).toContain("running unit tests");
    expect(p.app.querySelector(".strip-now")?.textContent).not.toContain("chatting in team");
    expect(p.app.querySelector<HTMLElement>(".room-body")!.dataset.pulse).toBe("off");
    expect(p.app.querySelector(".strip-band")?.textContent).toContain("quiet for");
  });

  it("handles mobile drawer Team flows: promote closes drawer, closed Team suppresses read until reopen (forced needs refresh), Escape keeps drawer open", async () => {
    const wasMatchMedia = globalThis.matchMedia;
    globalThis.matchMedia = ((q: string) => ({ matches: q.includes("max-width"), media: q })) as unknown as typeof matchMedia;
    let mentionUnread = true;
    let needsReads = 0;
    const mentionReads: string[] = [];
    const get = (async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      if (url.startsWith("/api/needs")) {
        if (url.includes("room=")) needsReads++; // the count in the top bar reads every room's
        const items = mentionUnread ? [{
          kind: "mention", id: "seq:2", what: "@bob mentioned you in Team",
          url: "https://maku.example/r/3kq7x2ma#team",
          action: { kind: "mention", label: "open the Team tab", url: "https://maku.example/r/3kq7x2ma#team" },
        }] : [];
        return new Response(JSON.stringify({ apiVersion: "needs/v1", items }), { status: 200 });
      }
      if (url === "/api/rooms/3kq7x2ma/mentions/read" && method === "POST") {
        mentionReads.push(url);
        const read = mentionUnread ? 1 : 0;
        mentionUnread = false;
        return new Response(JSON.stringify({ read }), { status: 200 });
      }
      if (url === "/api/rooms/3kq7x2ma/participants") {
        return new Response(JSON.stringify({ participants: ["alice", "bob"] }), { status: 200 });
      }
      return new Response("", { status: 404 });
    }) as typeof fetch;

    const p = page(get);
    document.body.append(p.app);
    try {
      p.join(snapshot({ principal: "human:alice", role: "collaborator" }), 0);
      await vi.advanceTimersByTimeAsync(0);
      expect(needsReads).toBe(1);
      expect(p.app.querySelector('.needs li.need[data-kind="mention"]')).not.toBeNull();

      const dots = p.app.querySelector<HTMLButtonElement>(".rail-dots")!;
      const rail = p.app.querySelector<HTMLElement>("#task-rail")!;
      const teamTab = p.app.querySelector<HTMLButtonElement>('.rail-tab[data-tab="team"]')!;

      // Open mobile drawer, switch to Team (clears initial mention), then close drawer while staying on Team tab.
      dots.click();
      teamTab.click();
      await vi.advanceTimersByTimeAsync(0);
      expect(mentionReads).toHaveLength(1);
      // Forced refresh bypassed the 5 s routeEvery cadence and cleared the mention card immediately.
      expect(needsReads).toBe(2);
      expect(p.app.querySelector('.needs li.need[data-kind="mention"]')).toBeNull();

      p.app.querySelector<HTMLButtonElement>(".rail-close")!.click();
      expect(rail.classList.contains("open")).toBe(false);

      // Live mention arrives while drawer is CLOSED (even though Team tab is active): must mark unread, NOT mark read.
      mentionUnread = true;
      p.last().recv({
        type: "event",
        event: {
          v: 1, id: "e1", seq: 1, roomId: "3kq7x2ma",
          actor: { kind: "human", id: "human:bob" },
          type: "message", origin: "client", ts: "2026-12-19T12:00:05Z",
          redactions: [],
          payload: { kind: "team_comment", text: "Hey @alice, check retry logic", delivery: "none", via: "web", mentions: ["alice"] },
        },
      });
      await vi.advanceTimersByTimeAsync(0);
      expect(mentionReads).toHaveLength(1); // NOT auto-read while drawer is closed
      expect(dots.querySelector(".rail-dots-unread")).not.toBeNull();

      // Reopening the drawer directly onto Team clears unread, marks mentions read, and forces a needs refresh.
      dots.click();
      await vi.advanceTimersByTimeAsync(0);
      expect(rail.classList.contains("open")).toBe(true);
      expect(dots.querySelector(".rail-dots-unread")).toBeNull();
      expect(mentionReads).toHaveLength(2);
      expect(needsReads).toBe(3);

      // Opening @mention autocomplete and pressing Escape dismisses the menu WITHOUT closing the drawer.
      const teamBox = p.app.querySelector<HTMLTextAreaElement>('.team-composer textarea[name="teamText"]')!;
      teamBox.value = "Ping @bo";
      teamBox.selectionStart = teamBox.selectionEnd = teamBox.value.length;
      teamBox.dispatchEvent(new Event("input", { bubbles: true }));
      await vi.advanceTimersByTimeAsync(0);
      const mentionMenu = p.app.querySelector<HTMLElement>(".team-mentions")!;
      expect(mentionMenu.hidden).toBe(false);
      teamBox.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true }));
      expect(mentionMenu.hidden).toBe(true);
      expect(rail.classList.contains("open")).toBe(true);

      // Clicking "Use as agent note" closes the mobile drawer and focuses Guide agent textarea.
      p.app.querySelector<HTMLButtonElement>(".team-promote")!.click();
      expect(rail.classList.contains("open")).toBe(false);
      const guideBox = p.app.querySelector<HTMLTextAreaElement>('footer .composer textarea[name="text"]')!;
      expect(guideBox.value).toBe("Hey @alice, check retry logic");
      expect(document.activeElement).toBe(guideBox);
    } finally {
      p.app.remove();
      globalThis.matchMedia = wasMatchMedia;
    }
  });
});
