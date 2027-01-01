// SPDX-License-Identifier: Apache-2.0

import { answers } from "./busy";
import type { Frame, RoomEvent, Snapshot } from "./conn";
import { copyButton } from "./copy";
import { absoluteTime, clockTime } from "./format";
import { reasonText } from "./reasons";
import { icon } from "./icons";
import { personEl, personName } from "./person";
import type { RoomState } from "./room-state";
import { anywayWords, type WaitsFor } from "./run-status";
import type { Summary } from "./summary";

// Human copy for an ack's rejected reason (docs/reference/api.md, Actions).

// The element id of an approval's card in the needs-you panel: the broker's
// <room>#<approvalId> link lands here.
export const approvalAnchor = (approvalId: string) => `approval-${approvalId}`;

// A reason one act's refusal means something narrower by: keyed "<kind>:<reason>".
const actRejections: Record<string, string> = {
  // internal/humanapi/acts.go message: empty, or over envelope.MaxHumanMessage bytes.
  "message:bad_action": "The broker refused the message: it is empty, or over 16 KiB once encoded as UTF-8. Shorten it, then send it again.",
  "driver_give:bad_action": "The broker refused the give: a give goes to a member who can drive, or to the room's system holder.",
  // internal/humanapi/acts.go steerNow: empty, or over intent.MaxSteerText bytes.
  "steer_now:bad_action": "The broker refused the steer: it is empty, or over 1 KiB once encoded as UTF-8. Shorten it, or switch to Next run.",
  // internal/humanapi/acts.go teamComment: empty, over 16 KiB, or disallowed characters.
  "team_comment:bad_action": "The broker refused the comment: it is empty, over 16 KiB, or contains disallowed characters.",
  // internal/humanapi/acts.go invite: @github-login lookup failures.
  "invite:not_linked": "That GitHub user has not linked their Maku account yet: ask them to sign in and link GitHub, or invite their human:<sub>.",
  "retry:not_maintainer": "Only a maintainer of the repository, or whoever asked for the task, with write on it, starts it.",
  "invite:access_unverified": "Could not verify that GitHub account right now. Retry, or invite their human:<sub>.",
};

// rejection is a refused act's copy; kind, the act's own (PendingActs.ack), picks its narrower words.
export function rejection(reason: string, kind = ""): string {
  return actRejections[`${kind}:${reason}`] ?? reasonText(reason);
}

// The part of a RoomConnection the controls use.
export interface Sender { send(frame: Record<string, unknown>): boolean }

let clientSeq = 0;

export function el<K extends keyof HTMLElementTagNameMap>(tag: K, props: Partial<HTMLElementTagNameMap[K]> = {}): HTMLElementTagNameMap[K] {
  return Object.assign(document.createElement(tag), props);
}

export function button(label: string, act: string, onClick: () => void): HTMLButtonElement {
  const b = el("button", { type: "button", textContent: label });
  b.dataset.act = act;
  b.onclick = onClick;
  return b;
}

// drives is who holds the driver token, in the dock's session line.
export function drives(driver: string, you?: string, login?: string): string {
  if (!driver) return "nobody drives";
  const who = personName({ principal: driver, login }, you);
  return who === "you" ? "you drive" : `${who} drives`;
}

// named gives a field its accessible name: a placeholder is not one (R10).
export function named<T extends HTMLElement>(e: T, label: string): T {
  e.setAttribute("aria-label", label);
  return e;
}

export function select(name: string, label: string, options: [string, string][]): HTMLSelectElement {
  const s = named(el("select", { name }), label);
  for (const [value, text] of options) s.append(el("option", { value, textContent: text }));
  return s;
}

interface Row { key: string; sig: string; build: () => HTMLElement }

// keyed renders rows into list, rebuilding a row only when its sig changes and
// moving none already in place: the row a human is in keeps its focus (R10).
export function keyed(list: HTMLElement) {
  const held = new Map<string, { sig: string; node: HTMLElement }>();
  return (rows: Row[]) => {
    const keys = new Set(rows.map((r) => r.key));
    for (const [key, h] of held) if (!keys.has(key)) { h.node.remove(); held.delete(key); }
    let prev: HTMLElement | null = null;
    for (const r of rows) {
      let h = held.get(r.key);
      if (!h || h.sig !== r.sig) {
        const node = r.build();
        h?.node.replaceWith(node);
        held.set(r.key, (h = { sig: r.sig, node }));
      }
      if ((prev ? prev.nextElementSibling : list.firstElementChild) !== h.node) {
        if (prev) prev.after(h.node); else list.prepend(h.node);
      }
      prev = h.node;
    }
  };
}

// Every act carries the epoch it was decided on; the broker fences driver-only
// actions on it (§2). Returns its clientSeq, or 0 when the socket is not open.
export function act(conn: Sender, state: RoomState, action: Record<string, unknown>): number {
  const seq = ++clientSeq;
  return conn.send({ type: "act", clientSeq: seq, driverEpoch: state.driverEpoch, action }) ? seq : 0;
}

// claimText is a run's rendered AgentRun as the owner applies it, where no factory starts runs.
// JSON escapes every newline in a string, so no line of it can be a bare EOF.
export function claimText(result: unknown): string {
  return `# Apply this manifest to start the run:\nkubectl create -f - <<'EOF'\n${JSON.stringify(result, null, 2)}\nEOF`;
}

// approvalCard shows one approval, read-only: the command it would run first (the
// call's own, else its class), then the class, the run and the deadline, and the raw
// action as text behind a toggle (T3). render.ts shows an approval_requested event with
// it; the needs-you panel (needs.ts) adds the link to the call and the decide controls.
// withCall puts the call id in the meta line, for the raw log, where no link reaches the call.
export function approvalCard(a: { class: string; runId?: string; callId: string; action: unknown; expiresAt: string },
  tag: "li" | "div" = "div", withCall = false): HTMLElement {
  const li = el(tag, { className: "approval" });
  const due = new Date(a.expiresAt);
  // Today's deadline shows its time; another day's, its date too (R11).
  const when = isNaN(due.getTime()) ? "?" : due.toDateString() === new Date().toDateString() ? clockTime(due) : absoluteTime(a.expiresAt);
  const command = (a.action as { command?: unknown } | null)?.command;
  const json = el("details", { className: "approval-json" });
  json.append(el("summary", { textContent: "Action" }), el("pre", { textContent: JSON.stringify(a.action ?? null, null, 2) }));
  li.append(
    el("pre", { className: "approval-command", textContent: typeof command === "string" && command ? command : a.class }),
    el("div", { className: "approval-meta", textContent: `${a.class}${a.runId ? " · run " + a.runId : ""}${withCall ? " · call " + a.callId : ""} · expires ${when}` }),
    json,
  );
  return li;
}

// hasControls: a collaborator and up acts; a watcher only reads, unless it is an
// approver, which decides whatever its role (policy Decide).
export function hasControls(you: Snapshot["you"]): boolean {
  return you.role !== "watcher" || you.approver;
}

// labelled wraps a field in a visible label: the text a sighted human reads, while
// named() keeps the field's accessible name (R10). No placeholder stands in for either.
export function labelled(text: string, field: HTMLElement, cls = "field"): HTMLLabelElement {
  const l = el("label", { className: cls });
  l.append(el("span", { textContent: text }), field);
  return l;
}

// renderFetchError lives in states.ts; re-exported until its last importer moves.
export { renderFetchError } from "./states";

// A confirm button's span, with disarm: whoever hides it puts the ask back.
export type Confirm = HTMLSpanElement & { disarm(): void };

// What a confirm asks, beyond its label: all optional.
export interface ConfirmOptions {
  // ask false runs the act on the first press, unasked (default: every press asks first).
  ask?: () => boolean;
  // asking is the armed button's text (default "Confirm: <label>"): the act it will do.
  asking?: string;
  // note says what the act will do, beside the armed button and as its description.
  note?: () => string;
  // tone is the button's dress (default "plain"): destructive only for an act that ends or discards
  // something, primary for the one act its card is for.
  tone?: "destructive" | "primary" | "plain";
}
let noteIds = 0;

// confirmButton is the button of an act that must not start by accident: the first click asks ("Confirm: label")
// beside a cancel, the second does it. The ask goes back after 10 s, on cancel, or on
// disarm (the control was hidden), so a stale confirm never fires on a stray click. ready,
// when given, is checked before the ask: false keeps the button unarmed. The span is a
// polite live region: the ask is announced.
export function confirmButton(label: string, act: string, onConfirm: () => void, ready: () => boolean = () => true,
  o: ConfirmOptions = {}): Confirm {
  const span = el("span", { className: "confirm" });
  span.setAttribute("aria-live", "polite");
  const cancel = button("Cancel", `${act}-cancel`, () => { reset(); main.focus(); });
  const note = el("span", { className: "confirm-note", id: `confirm-note-${++noteIds}` });
  let timer: ReturnType<typeof setTimeout> | undefined;
  const reset = () => {
    const focused = document.activeElement === cancel; // the cancel goes: its focus moves to the button
    clearTimeout(timer);
    timer = undefined;
    main.textContent = label;
    main.removeAttribute("aria-describedby");
    cancel.remove();
    note.remove();
    if (focused) main.focus();
  };
  const armTimer = () => {
    clearTimeout(timer);
    timer = setTimeout(reset, confirmFor);
  };
  const main = button(label, act, () => {
    if (timer === undefined) {
      if (!ready()) return;
      if (o.ask && !o.ask()) { onConfirm(); return; }
      main.textContent = o.asking ?? `Confirm: ${label.charAt(0).toLowerCase()}${label.slice(1)}`;
      main.after(cancel);
      if (o.note) {
        note.textContent = o.note();
        cancel.after(note);
        main.setAttribute("aria-describedby", note.id);
      }
      armTimer();
      return;
    }
    reset();
    onConfirm();
  });
  span.addEventListener("focusin", () => { if (timer !== undefined) armTimer(); });
  span.addEventListener("keydown", (e) => {
    if (timer === undefined) return;
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      reset();
      main.focus();
      return;
    }
    armTimer();
  });
  if (o.tone && o.tone !== "plain") main.classList.add(o.tone);
  span.append(main);
  return Object.assign(span, { disarm: () => { if (timer !== undefined) reset(); } });
}

// hiddenWithin is whether e, or an ancestor up to root, is hidden.
function hiddenWithin(e: HTMLElement, root: HTMLElement): boolean {
  for (let n: HTMLElement | null = e; n && n !== root.parentElement; n = n.parentElement) if (n.hidden) return true;
  return false;
}
const confirmFor = 10_000;

// endedPhases are the task phases a cancel answers not_running for (internal/factory/api), and a
// room's own Closed and Sealed. Escalated is not one: a stop there ends the task and may discard its
// pull request, branch and issue, which no other act on the page does.
const endedPhases = new Set(["Done", "NoOp", "Rejected", "Reverted", "Stopped", "Closed", "Sealed", "Merged"]);

// runRoles are the roles a human starts a run as: the broker's runRoles
// (internal/humanapi/startrun.go), which roles.test.ts reads to keep the two equal. The tester
// is the factory's alone (tester F3).
export const runRoles = ["implementer", "reviewer", "triager"];

function group(cls: string, title: string): HTMLElement {
  const s = el("section", { className: `group ${cls}` });
  s.append(el("h2", { textContent: title }));
  return s;
}

// mountStop renders the room header's single Stop button behind a two-press confirm, with
// "discard" as a checkbox inside that confirm (phase G2). Shown only while a task is live, the
// room is open, and the viewer may stop (owner always via cancel; owner or collaborator when the
// broker enables the stop room act).
// How long a stop the broker took may leave the task running before the control says so.
export const stopStallAfter = 30_000;
const stopStalledText = "Sent, but the task has not moved yet — see the room log.";

export function mountStop(root: HTMLElement, conn: Sender, state: RoomState, you: () => Snapshot["you"] | undefined,
  useStopAct: () => boolean = () => false) {
  const span = el("span", { className: "confirm stop-control", hidden: true });
  span.setAttribute("aria-live", "polite");
  const discard = el("input", { type: "checkbox", name: "stopDiscard" });
  const discardLabel = el("label", { className: "stop-discard" });
  // sayDiscard says what a discard takes: with a task that asks about a dropped issue, what waits behind it too.
  const sayDiscard = (behind = 0) => {
    const what = `Discard PR, branch and issue${behind ? `, and the tasks that wait behind it (${behind})` : ""}`;
    named(discard, `${what} (closes pull request, deletes agent branch and closes issue as not planned)`);
    discardLabel.replaceChildren(discard, ` ${what}`);
  };
  sayDiscard();
  const cancel = button("Cancel", "stop_task-cancel", () => { reset(); main.focus(); });
  let timer: ReturnType<typeof setTimeout> | undefined;
  let taskLive = false;
  const reset = () => {
    const focused = document.activeElement === cancel || document.activeElement === discard;
    clearTimeout(timer);
    timer = undefined;
    main.textContent = "Stop";
    discard.checked = false;
    discardLabel.remove();
    cancel.remove();
    if (focused) main.focus();
  };
  const armTimer = () => {
    clearTimeout(timer);
    timer = setTimeout(reset, confirmFor);
  };
  const main = button("Stop", "stop_task", () => {
    if (timer === undefined) {
      main.textContent = "Confirm: stop";
      main.after(discardLabel, cancel);
      armTimer();
      return;
    }
    const alsoDiscard = discard.checked;
    reset();
    const kind = useStopAct() ? "stop" : "cancel";
    sent = act(conn, state, alsoDiscard ? { kind, discard: true } : { kind });
    clearTimeout(stall);
    if (!sent) { say("Not connected: the stop was not sent. Retry once the room is live."); return; }
    main.disabled = true; // one stop at a time, until the broker answers
    say("Sending stop…");
    stall = setTimeout(() => { if (sent) { sent = 0; main.disabled = false; say(stopStalledText); } }, stopStallAfter);
  });
  span.addEventListener("focusin", () => { if (timer !== undefined) armTimer(); });
  span.addEventListener("keydown", (e) => {
    if (timer === undefined) return;
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      reset();
      main.focus();
      return;
    }
    armTimer();
  });
  main.classList.add("destructive");
  // What the broker answered the stop, in place beside it.
  const status = el("span", { className: "stop-ack" });
  status.setAttribute("role", "status");
  const say = (text: string) => { status.textContent = text; };
  let sent = 0; // the clientSeq of the stop awaiting its ack
  let stall: ReturnType<typeof setTimeout> | undefined;
  span.append(main, status);
  root.append(span);
  const disarm = () => { if (timer !== undefined) reset(); };
  const refresh = () => {
    const viewer = you();
    const canStop = !!viewer && !state.sealed && taskLive && (viewer.role === "owner" || (useStopAct() && viewer.role === "collaborator"));
    span.hidden = !canStop;
    if (span.hidden) disarm();
  };
  return {
    refresh,
    // onAck takes every ack and answers only the stop's: accepted, it says so and the button waits
    // for the task to end; refused, it says why and gives the button back.
    onAck(f: Frame) {
      if (!sent || f.clientSeq !== sent) return;
      clearTimeout(stall);
      if (f.rejected) { sent = 0; main.disabled = false; say(rejection(f.rejected)); return; }
      say("Stop requested — the task is stopping.");
      stall = setTimeout(() => { sent = 0; main.disabled = false; say(stopStalledText); }, stopStallAfter);
    },
    setSummary(sum?: Summary) {
      const phase = sum?.status?.phase ?? "";
      taskLive = phase !== "" && !endedPhases.has(phase);
      sayDiscard(sum?.status?.waitsFor?.behind);
      refresh();
    },
    disarm,
  };
}

// mountStartAnyway renders Start anyway before the room's Stop, while the task only waits for another issue: today's
// retry, for whoever may act here where the broker takes that act (on). The factory still asks for a maintainer.
export function mountStartAnyway(root: HTMLElement, conn: Sender, state: RoomState, you: () => Snapshot["you"] | undefined, on: () => boolean) {
  const acks = answers(stopStallAfter);
  const status = el("span", { className: "stop-ack" });
  status.setAttribute("role", "status");
  let waits: WaitsFor | undefined; // the issue it waits for
  let sent = 0;
  let stall: ReturnType<typeof setTimeout> | undefined;
  const start = confirmButton("Start anyway", "start_anyway", () => {
    const b = start.querySelector("button")!;
    const seq = act(conn, state, { kind: "retry" });
    clearTimeout(stall);
    stall = undefined;
    if (!seq) { sent = 0; status.textContent = "Not connected: the task was not started. Retry once the room is live."; return; }
    sent = seq;
    b.disabled = true;
    status.textContent = "Sending…";
    void acks.wait(seq).then((f) => {
      if (sent !== seq) return;
      if (!f) { sent = 0; b.disabled = false; status.textContent = stopStalledText; return; }
      if (f.rejected) { sent = 0; b.disabled = false; status.textContent = rejection(f.rejected, "retry"); return; }
      b.disabled = true; // taken: the page's next summary says that the task has started
      status.textContent = "Start requested — a run starts next.";
      stall = setTimeout(() => {
        if (sent !== seq) return;
        sent = 0;
        b.disabled = false;
        status.textContent = stopStalledText;
      }, stopStallAfter);
    });
  }, undefined, { note: () => `It starts now, without waiting for ${anywayWords(waits)}.` });
  start.hidden = true;
  start.append(status);
  root.prepend(start);
  const refresh = () => {
    const role = you()?.role;
    start.hidden = state.sealed || !waits || !on() || (role !== "owner" && role !== "collaborator");
    if (start.hidden) {
      sent = 0;
      clearTimeout(stall);
      stall = undefined;
      start.disarm();
      start.querySelector("button")!.disabled = false;
      status.textContent = "";
    }
  };
  return {
    refresh,
    offered: () => !start.hidden,
    onAck: acks.onAck,
    setSummary(s?: Summary) {
      waits = s?.status.phase === "Triaged" ? s.status.waitsFor : undefined;
      refresh();
    },
  };
}

// mountControls renders what a collaborator and up can do, in named groups: Run (start a
// run as a role), Driver (the token, interrupt), the queue, and Room (members, invite, close),
// the last behind a toggle and for owners only. The composer docks at the page's foot
// (mountComposer). Approvals are decided in the needs-you panel (needs.ts). Room text goes in
// as text only (T10). The buttons follow the policy (internal/policy); the broker still decides.
// say sets the footer's notice.
export function mountControls(root: HTMLElement, conn: Sender, state: RoomState, you: Snapshot["you"], say: (text: string) => void) {
  const send = (action: Record<string, unknown>) => act(conn, state, action);
  const isDriver = () => state.driver === you.principal;
  const isOwner = () => you.role === "owner";

  // Run: start a run as a role. The PR URL shows for a reviewer only; egress is advanced.
  const run = group("group-run", "Run");
  const hand = el("form", { className: "hand" });
  const role = select("role", "Start a run as", runRoles.map((r): [string, string] => [r, r]));
  const prUrl = named(el("input", { name: "prUrl", type: "url", spellcheck: false, autocomplete: "off" }), "Pull request URL (reviewer only)");
  const prLabel = labelled("Pull request URL", prUrl);
  const egress = named(el("input", { name: "egress", spellcheck: false, autocomplete: "off" }), "Egress allow-lists (comma-separated)");
  const advanced = el("details", { className: "advanced" });
  advanced.append(el("summary", { textContent: "Advanced" }), labelled("Egress allow-lists (comma-separated)", egress));
  const showPr = () => { prUrl.hidden = prLabel.hidden = role.value !== "reviewer"; };
  role.onchange = showPr;
  showPr();
  hand.append(labelled("Start a run as", role), prLabel, el("button", { type: "submit", textContent: "Start run" }), advanced);
  hand.onsubmit = (e) => {
    e.preventDefault();
    const action: Record<string, unknown> = { kind: "start_run", role: role.value };
    if (role.value === "reviewer" && prUrl.value.trim()) action.prUrl = prUrl.value.trim(); // reviewer only (docs/reference/api.md)
    const profiles = egress.value.split(",").map((s) => s.trim()).filter(Boolean);
    if (profiles.length) action.egressProfiles = profiles;
    send(action);
  };
  const manifest = el("div", { className: "manifest", hidden: true });
  const claim = el("pre");
  const copyBtn = copyButton("Copy", () => claim.textContent ?? "");
  manifest.append(claim, copyBtn);
  run.append(hand, manifest);

  // Driver: the fields stay mounted and toggle hidden: a refresh never takes the
  // focus or the text of a field the human is in (R10).
  const drv = group("group-driver", "Driver");
  const holder = el("span", { className: "driver-holder" });
  const giveTo = named(el("input", { name: "giveTo", spellcheck: false, autocomplete: "off" }), "Give to (the driver token, to human:<sub> or system:factory)");
  const giveLabel = labelled("Give to", giveTo);
  const give = button("Give", "driver_give", () => {
    const to = giveTo.value.trim();
    if (!to) { giveTo.focus(); return; }
    if (send({ kind: "driver_give", to })) giveTo.value = "";
  });
  const interrupt = confirmButton("Interrupt", "interrupt", () => send({ kind: "interrupt" }), undefined, { tone: "destructive" });
  // A system holder (the factory) yields at once (internal/humanapi/acts.go driver_request), and its
  // task's next run waits while a human drives: that press asks first. A human holder is only asked.
  const request = confirmButton("Request driver token", "driver_request", () => send({ kind: "driver_request" }), undefined, {
    ask: () => state.driver.startsWith("system:"),
    asking: "Confirm: take the token now",
    note: () => takeoverNote(state.driver, state.running()),
  });
  const takeReason = named(el("input", { name: "takeReason", maxLength: 256, autocomplete: "off" }), "Why take it (the driver token)");
  const takeLabel = labelled("Why take it", takeReason);
  // The reason is checked before the ask: a confirm with nothing to send is no confirm.
  const take = confirmButton("Take over", "driver_take", () => {
    const reason = takeReason.value.trim();
    if (reason && send({ kind: "driver_take", reason })) takeReason.value = "";
  }, () => {
    if (takeReason.value.trim()) return true;
    say("Say why you take over.");
    takeReason.focus();
    return false;
  }, { note: () => takeNote(state.driver, state.login(state.driver)) });
  const driver = el("div", { className: "driver" });
  driver.append(holder, giveLabel, give, interrupt, request, takeLabel, take);
  drv.append(driver);
  const renderDriver = () => {
    holder.replaceChildren("driver: ", personEl(state.driver, { login: state.login(state.driver), you: you.principal }));
    for (const e of [giveLabel, give, interrupt]) e.hidden = !isDriver();
    request.hidden = isDriver();
    if (!state.driver.startsWith("system:")) request.disarm(); // the token left the factory: ask anew
    for (const e of [takeLabel, take]) e.hidden = isDriver() || !isOwner();
  };

  // The queue: what waits for the next run's brief. steer now prompts the running agent
  // with it, so it asks first.
  const queueBox = el("div", { className: "group-queue" });
  const queue = el("ul", { className: "queue" });
  queue.setAttribute("aria-label", "Queued for the next run");
  queueBox.append(el("p", { className: "group-label", textContent: "Queued for the next run" }), queue);
  const queueRows = keyed(queue);
  const renderQueue = () => queueRows(state.queue().map((q) => {
    const edit = !state.sealed && q.author === you.principal; // author only (D8)
    const remove = !state.sealed && (q.author === you.principal || isDriver()); // sealed: every action answers sealed
    const promote = !state.sealed && isDriver();
    return { key: String(q.ref), sig: `${edit} ${remove} ${promote}`, build: () => {
      const li = el("li");
      li.append(`#${q.ref} `, personEl(q.author, { login: state.login(q.author), you: you.principal }), el("span", { textContent: `: ${q.text}` }));
      if (edit) {
        const editBtn = button("Edit", "edit_queued", () => {
          if (li.querySelector("form.queue-edit")) return;
          const form = el("form", { className: "queue-edit" });
          const input = named(el("textarea", { name: "text", rows: 2 }), "Edit queued instruction");
          input.value = q.text;
          const close = () => {
            form.remove();
            editBtn.hidden = false;
            editBtn.focus();
          };
          const save = button("Save", "replace_queued", () => {});
          save.type = "submit";
          const cancel = button("Cancel", "cancel_edit_queued", close);
          form.onsubmit = (e) => {
            e.preventDefault();
            const text = input.value.trim();
            if (!text) { input.focus(); return; }
            send({ kind: "replace_queued", ref: q.ref, text });
            close();
          };
          form.append(input, save, cancel);
          editBtn.hidden = true;
          li.append(form);
          input.focus();
        });
        li.append(editBtn);
      }
      if (remove) li.append(named(button("Remove", "remove_queued", () => send({ kind: "remove_queued", ref: q.ref })), `Remove queued instruction #${q.ref}`));
      if (promote) li.append(confirmButton("Steer now", "promote_queued", () => send({ kind: "promote_queued", ref: q.ref })));
      return li;
    } };
  }));

  // Room: owner-only, and an admin is an owner in every room (policy Invite, Close): the
  // same acts the broker checks again, so a hidden control is a courtesy and never the gate.
  const room = el("details", { className: "group group-room" });
  room.append(el("summary", { textContent: "Room" }));
  const memberList = el("ul", { className: "members" });
  memberList.setAttribute("aria-label", "Members");
  const memberRows = keyed(memberList);
  const inviteForm = el("form", { className: "invite" });
  const invitee = named(el("input", { name: "invitee", spellcheck: false, autocomplete: "off" }), "Invite @github-login (or human:<sub>)");
  const inviteHint = el("span", { className: "hint", id: `invite-hint-${++noteIds}`, textContent: "Use @github-login or human:<sub>." });
  invitee.setAttribute("aria-describedby", inviteHint.id);
  const memberRole = select("memberRole", "as (the invited member's role)", [["watcher", "watcher"], ["collaborator", "collaborator"], ["owner", "owner"]]);
  memberRole.value = "collaborator";
  const approver = named(el("input", { name: "inviteApprover", type: "checkbox" }), "approver (may decide approvals)");
  const approverLabel = el("label", { textContent: " approver" });
  approverLabel.prepend(approver);
  let invited = { seq: 0, who: "" };
  const invite = () => {
    const principal = invitee.value.trim();
    if (!principal) { invitee.focus(); return; }
    invited = { seq: send({ kind: "invite", principal, memberRole: memberRole.value, approver: approver.checked }), who: invitee.value };
  };
  inviteForm.append(labelled("Invite @github-login", invitee), labelled("as", memberRole), approverLabel, button("Invite", "invite", invite), inviteHint);
  inviteForm.onsubmit = (e) => { e.preventDefault(); invite(); };
  // Closing seals the room for good: it asks first.
  const closer = confirmButton("Close room", "close", () => send({ kind: "close" }), undefined, { tone: "destructive" });
  room.append(memberList, inviteForm, closer);
  room.addEventListener("toggle", () => { if (!room.open) closer.disarm(); }); // folded away is hidden too

  // Mounted once: refresh toggles hidden, never re-mounts (R10).
  root.replaceChildren(run, drv, queueBox, room);
  const showResult = (result: unknown) => {
    if (!result) return;
    claim.textContent = claimText(result);
    manifest.hidden = false;
  };
  return {
    refresh() {
      // A watcher who is an approver decides in the needs-you panel, and gets nothing here.
      const watcher = you.role === "watcher";
      // A sealed room takes no run and no token: only its queue and its members remain.
      run.hidden = watcher || state.sealed || !(isDriver() || isOwner());
      manifest.hidden = !claim.textContent;
      drv.hidden = watcher || state.sealed;
      queueBox.hidden = watcher || state.queue().length === 0;
      room.hidden = !isOwner();
      for (const e of [inviteForm, closer]) e.hidden = state.sealed;
      renderDriver();
      renderQueue();
      memberRows(state.members().map((m) => {
        const rest = ` · ${m.role}${m.approver ? " · approver" : ""}`;
        return { key: m.principal, sig: rest, build: () => {
          const li = el("li");
          li.append(personEl(m.principal, { login: state.login(m.principal), you: you.principal }), rest);
          return li;
        } };
      }));
      // A confirm armed and then hidden (by the token moving, a seal, a role change) asks again.
      for (const c of [interrupt, take, request, closer, ...queue.querySelectorAll<Confirm>(".confirm")]) if (hiddenWithin(c, root)) c.disarm();
    },
    // result is a start_run ack's rendered AgentRun, before SP3 (ruling P14).
    showResult,
    setSummary(_sum: Summary) {},
    // onAck takes every ack: an accepted one clears the invite it came from, if unedited
    // since, and shows a claim it carries.
    onAck(f: Frame) {
      if (f.rejected) return;
      if (f.clientSeq && f.clientSeq === invited.seq && invitee.value === invited.who) invitee.value = "";
      showResult(f.result);
    },
  };
}

// The two places agent guidance can go: Now (next step) while a run is live, or Next run
// (added to the next run's brief). Human-only discussion lives in the dedicated Team rail tab.
const guideModes: [value: "now" | "queued", label: string][] = [
  ["now", "Now (next step)"],
  ["queued", "Next run"],
];

// maxMessageBytes is the broker's cap on a message's text, in UTF-8 bytes (envelope.MaxHumanMessage);
// over it the act is refused bad_action. maxFrameBytes is the act frame's (humanapi maxClientFrame):
// over it the broker closes the socket, which reads as a dropped connection.
export const maxMessageBytes = 16 << 10;
const maxFrameBytes = 2 * maxMessageBytes;
// The act frame around the text: type, clientSeq, driverEpoch, kind and delivery, with room to spare.
const frameOverhead = 256;
// The counter shows from here: a message this close to the cap is about to meet it.
const nearBytes = maxMessageBytes * 0.8;
const utf8 = new TextEncoder();

// messageSize is text as the broker counts it: its UTF-8 bytes, and over "bytes" past the cap,
// or "frame" when its JSON escapes (a quote, a backslash, a control character) push the act
// frame past what the socket takes. JSON grows a byte to six at most (a control character), so a short text
// skips the encoding.
export function messageSize(text: string): { bytes: number; over: "" | "bytes" | "frame" } {
  const bytes = utf8.encode(text).length;
  if (bytes > maxMessageBytes) return { bytes, over: "bytes" };
  if (bytes * 6 + frameOverhead > maxFrameBytes && utf8.encode(JSON.stringify(text)).length + frameOverhead > maxFrameBytes) return { bytes, over: "frame" };
  return { bytes, over: "" };
}
const size = (n: number) => n < 1024 ? `${n} bytes` : `${(n / 1024).toFixed(1)} KiB`;
// maxSteerBytes is Now (next step)'s steer_now cap (intent.MaxSteerText): a steer is a short correction.
export const maxSteerBytes = 1 << 10;
const tooLongToSteer = "Too long for Now (next step): it takes at most 1 KiB. Shorten it, or switch to Next run.";
const tooLongForHolderSteer = "Too long to queue for the current driver: it takes at most 1 KiB. Shorten it.";
const tooLong = {
  bytes: "Too long to send: a message holds at most 16 KiB. Shorten it, or split it into two messages.",
  frame: "Too long to send once encoded: its quotes, backslashes or control characters take extra room. Shorten it, or split it into two messages.",
};

// takeoverNote is what requesting the token from a system holder does (internal/humanapi/acts.go
// driver_request; the factory's waiting_human_driver hold; internal/store/driver.go's lapse). While a
// run is on, it points to Now (next step) first, which reaches the agent and moves no token.
export function takeoverNote(holder: string, running = false): string {
  const who = personName({ principal: holder });
  const Who = who.charAt(0).toUpperCase() + who.slice(1);
  return (running ? "Now (next step) reaches the agent without the token: take it only to interrupt or drive the room. " : "") +
    `${Who} hands you the driver token at once, and its next run waits until you give the token back. ` +
    `It returns to ${who} if you are disconnected for 2 min or do not act for 15 min.`;
}

// takeNote is what an owner's Take over does, in one sentence: what stops, and how to give it back.
export function takeNote(holder: string, login?: string): string {
  return holder.startsWith("system:")
    ? "The factory starts no new run of this task until you give the driver token back, here under Driver."
    : `${holder ? personName({ principal: holder, login }) : "Nobody"} stops driving this room; give the driver token back here, under Driver.`;
}

// humanDriverCue explains what happens when another human holds the driver token while a run is live:
// sending queues via steer_now for the holder to promote or for the next run (D4).
function humanDriverCue(who: string): string {
  return `${who} drives this room — your note queues for them to steer, or waits for the next run. ` +
    "Request the driver token under Session › Driver.";
}

// undelivered is a harness's refusal of a steer in plain words: the bridge settles a 4xx no
// retry fixes as undeliverable, with its status code (internal/bridge/steer.go).
function undelivered(code: unknown): string {
  if (code === 413) return "it is too large for the agent's harness (HTTP 413)";
  return typeof code === "number" ? `the agent's harness refused it (HTTP ${code})` : "the agent's harness refused it";
}

// steerNowOutcome is a steer_now ack's result in words (internal/humanapi/acts.go steerNow):
// delivered means recorded for the running agent, whose bridge answers later (delivered or
// undeliverable); queued says why it waits for the next run.
function steerNowOutcome(r: { result?: string; reason?: string; holder?: string }, name: (principal: string) => string): ["ok" | "queued", string] | undefined {
  if (r.result === "delivered") return ["ok", "Your steer is on its way: the agent reads it at its next step."];
  if (r.result !== "queued") return undefined;
  if (r.reason === "steer_cap") return ["queued", "Steer limit reached for this run (10): your note is queued for the next run instead."];
  if (r.holder) return ["queued", `${name(r.holder)} drives this room now: your note is queued; they can steer it, or it waits for the next run.`];
  return ["queued", "The agent could not be steered just now: your note is queued for the next run."];
}

// draftKey is where a room's draft waits: sessionStorage, which a refresh keeps and closing
// the tab forgets, since a draft may hold a secret the human never sent.
const draftKey = (room: string) => `maku.draft.${room}`;

// mountGuideComposer renders the dock's Guide agent bar into root: visible label, textarea, one
// primary Send button, and a two-mode segmented toggle (Now (next step) while a run is live under
// a system driver or the viewer, and Next run). When another human holds the driver token during a
// live run, Now (next step) is replaced by an inline cue naming the holder and Send queues for them
// via steer_now. Hidden for Watchers and on sealed rooms. Ctrl or Cmd with Enter sends; Enter alone
// inserts a new line.
export function mountGuideComposer(root: HTMLElement, conn: Sender, state: RoomState, you: Snapshot["you"],
  o: { roomId?: string; storage?: Storage } = {}) {
  const nameOf = (principal: string) => personName({ principal, login: state.login(principal) }, you.principal);
  const isDriver = () => state.driver === you.principal;
  const isSystemDriver = () => state.driver.startsWith("system:");
  const otherHumanDriver = () => state.running() && !isDriver() && !isSystemDriver() && state.driver !== "";
  const canSteerMode = () => state.running() && (isDriver() || isSystemDriver());

  const idleLabel = "Add instruction for next run";
  const runningLabel = "Guide the agent";
  const fieldLabel = el("label", { className: "composer-label", htmlFor: "message-box", textContent: idleLabel });
  // The hard cap is generous: a paste is never cut short in silence, and Send, not the field,
  // refuses a message over the broker's bytes (a UTF-16 maxLength let 48 KiB of CJK through).
  const text = named(el("textarea", { name: "text", maxLength: 4 * maxMessageBytes, rows: 2, placeholder: `${idleLabel}…` }), idleLabel);
  text.setAttribute("aria-keyshortcuts", "/");
  text.id = "message-box"; // the skip link's target (room.ts)
  const textField = el("div", { className: "composer-field" });

  const group = el("fieldset", { className: "delivery" });
  group.append(el("legend", { textContent: "Deliver to" }));
  const radios = new Map<"now" | "queued", HTMLInputElement>();
  for (const [value, labelText] of guideModes) {
    const r = named(el("input", { type: "radio", name: "delivery", value, checked: value === "queued" }), labelText);
    r.setAttribute("aria-describedby", "delivery-notice delivery-hint");
    radios.set(value, r);
    const l = el("label", { className: "seg" });
    l.append(r, el("span", { textContent: labelText }));
    group.append(l);
  }
  const nowRadio = radios.get("now")!;
  const queuedRadio = radios.get("queued")!;
  const nowLabel = nowRadio.closest("label")!;
  const chosen = () => ([...radios.values()].find((r) => r.checked)?.value ?? "queued") as "now" | "queued";
  const usingSteerNow = () => state.running() && (otherHumanDriver() || (isSystemDriver() && chosen() === "now"));

  const hint = el("span", { id: "delivery-hint", className: "hint" });
  // One line over the field and Send: what it is for, what the message will do, the key that sends it.
  const head = el("div", { className: "composer-head" });
  head.append(fieldLabel, hint, el("span", { className: "hint keys", textContent: "Ctrl+Enter to send" }));
  textField.append(text);
  const showHint = () => {
    if (otherHumanDriver()) {
      hint.textContent = "";
      hint.hidden = true;
      return;
    }
    hint.hidden = false;
    if (chosen() === "now" && canSteerMode()) {
      hint.textContent = isSystemDriver()
        ? "Reaches the running agent at its next step without taking the driver token."
        : "Reaches the running agent at its next step, without interrupting it. A step waiting on an approval is rejected.";
    } else {
      hint.textContent = "Added to the next run's brief, never a reviewer's. It does not start a run.";
    }
  };
  // Steering a live run makes the human a prompter of the run: four-eyes keeps them from approving its push.
  const fourEyes = el("span", { id: "four-eyes-notice", className: "hint four-eyes-notice", hidden: true, textContent: "You will not be able to approve this run's push." });
  const showFourEyes = () => { fourEyes.hidden = state.sealed || !(canSteerMode() && chosen() === "now"); };
  // The notice sits beside the group it is about, so the page's act notice keeps its own.
  const notice = el("span", { id: "delivery-notice", className: "notice" });
  notice.setAttribute("role", "status");
  notice.setAttribute("aria-live", "polite");
  let userPicked: "now" | "queued" | null = null;
  group.onchange = () => {
    userPicked = chosen();
    notice.textContent = "";
    showHint();
    showFourEyes();
    measure();
  };
  // The size, only near a cap; the field names it as its description.
  const count = el("span", { id: "composer-count", className: "composer-count", hidden: true });
  text.setAttribute("aria-describedby", count.id);
  // The one place that says what became of this human's steer: on its way, queued and why,
  // delivered, or not delivered and why.
  const receipt = el("span", { className: "steer-receipt", hidden: true });
  receipt.setAttribute("role", "status");
  const say = (tone: "ok" | "queued" | "error" | "", words: string) => {
    receipt.textContent = words;
    receipt.dataset.tone = tone;
    receipt.hidden = !words;
  };
  const store = o.roomId ? o.storage ?? (typeof sessionStorage === "undefined" ? undefined : sessionStorage) : undefined;
  const keep = (value: string) => {
    if (!store || !o.roomId) return;
    try { if (value) store.setItem(draftKey(o.roomId), value); else store.removeItem(draftKey(o.roomId)); } catch { /* the draft stays in the field */ }
  };
  let live = true;
  let over: "" | "bytes" | "frame" = "";
  let steerOver = false; // over steer_now's 1 KiB
  let onDraftSent: (() => void) | undefined;
  let sent = { seq: 0, text: "", steerNow: false }; // the act awaiting its ack, seq 0 when none
  const label = el("span", { textContent: "Send" });
  const sync = () => {
    const busy = sent.seq !== 0;
    sendBtn.disabled = !live || busy || over !== "" || (usingSteerNow() && steerOver);
    label.textContent = busy ? "Sending…" : "Send";
    if (busy) sendBtn.setAttribute("aria-busy", "true"); else sendBtn.removeAttribute("aria-busy");
  };
  let tooLongShown = ""; // the too-long copy the notice holds, if any
  const measure = () => {
    const m = messageSize(text.value);
    over = m.over;
    steerOver = m.bytes > maxSteerBytes;
    const steerLimit = usingSteerNow();
    const steerNear = steerLimit && !over && m.bytes >= maxSteerBytes * 0.8;
    count.hidden = !over && !steerNear && m.bytes < nearBytes;
    count.textContent = over === "frame" ? "too long once encoded"
      : over ? `${size(m.bytes - maxMessageBytes)} over 16 KiB`
      : steerNear && steerOver ? `${size(m.bytes - maxSteerBytes)} over 1 KiB`
      : steerNear ? `${size(maxSteerBytes - m.bytes)} left for Now (next step)`
      : `${size(maxMessageBytes - m.bytes)} left`;
    count.dataset.over = String(over !== "" || (steerNear && steerOver));
    const nowNotice = over ? tooLong[over]
      : steerNear && steerOver ? (otherHumanDriver() ? tooLongForHolderSteer : tooLongToSteer)
      : "";
    if (nowNotice !== tooLongShown) {
      if (nowNotice) notice.textContent = nowNotice;
      else if (notice.textContent === tooLongShown) notice.textContent = "";
      tooLongShown = nowNotice;
    }
    sync();
  };
  const go = (action: () => Record<string, unknown> | undefined) => {
    if (sent.seq || !text.value.trim()) return; // one at a time: the last awaits its ack
    measure();
    if (over || (usingSteerNow() && steerOver)) return;
    const a = action();
    if (!a) return;
    const steerNow = a.kind === "steer_now";
    sent = { seq: act(conn, state, a), text: text.value, steerNow };
    if (sent.seq) { notice.textContent = ""; say("", ""); } // an act that went out supersedes the notice
    sync();
  };
  const sendBtn = button("", "message", () => go(() => {
    if (usingSteerNow()) return { kind: "steer_now", text: text.value };
    const delivery = canSteerMode() && chosen() === "now" ? "steering" : "queued";
    return { kind: "message", text: text.value, delivery };
  }));
  sendBtn.replaceChildren(label, icon("send"));
  sendBtn.classList.add("send"); // primary only while a run is on: refresh
  text.oninput = () => { keep(text.value); measure(); };
  text.onkeydown = (e) => {
    if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) {
      e.preventDefault(); // swallowed while Send is off, never a stray new line
      if (!sendBtn.disabled) sendBtn.click();
    }
  };
  const cue = el("span", { className: "hint steer-cue", hidden: true });
  const write = el("div", { className: "composer-write" });
  write.append(textField, sendBtn);
  const row = el("div", { className: "composer-row" });
  row.append(group, notice, cue, fourEyes, receipt, count);
  root.replaceChildren(head, write, row);
  if (store && o.roomId && !text.value) {
    try { text.value = store.getItem(draftKey(o.roomId)) ?? ""; } catch { /* no draft */ }
  }
  showHint();
  measure();
  // The seqs of this human's steering messages, steer_now included: a receipt names its ref.
  const mine = new Set<number>();
  let prevRunning = false;
  let wasCanSteerMode = false;
  let wasViewerDriver = isDriver();
  return {
    refresh() {
      const running = state.running();
      const canSteer = canSteerMode();
      const otherHuman = otherHumanDriver();
      const prevNowChecked = nowRadio.checked;

      const labelWords = running ? runningLabel : idleLabel;
      fieldLabel.textContent = labelWords;
      sendBtn.classList.toggle("primary", running);
      text.setAttribute("aria-label", labelWords);
      text.placeholder = `${labelWords}…`;

      if (canSteer) {
        group.hidden = false;
        nowLabel.hidden = false;
        cue.hidden = true;
        cue.textContent = "";
        if ((!prevRunning || !wasCanSteerMode) && userPicked !== "queued") {
          nowRadio.checked = true;
        }
      } else if (otherHuman) {
        nowLabel.hidden = true;
        group.hidden = true;
        cue.hidden = false;
        cue.textContent = humanDriverCue(nameOf(state.driver));
        if (wasViewerDriver && prevNowChecked) {
          notice.textContent = `You no longer hold the driver token: sending now queues your note for ${nameOf(state.driver)}.`;
        }
      } else {
        group.hidden = true; // Next run is the only choice, and the hint says it
        nowLabel.hidden = true;
        cue.hidden = true;
        cue.textContent = "";
        if (prevRunning && prevNowChecked && text.value.trim()) {
          notice.textContent = "No run is on now: your note will queue for the next run.";
        }
        queuedRadio.checked = true;
        if (!running) userPicked = null;
      }

      prevRunning = running;
      wasCanSteerMode = canSteer;
      wasViewerDriver = isDriver();
      showHint();
      showFourEyes();
      measure();
      root.hidden = you.role === "watcher" || state.sealed;
    },
    onAck(f: Frame) {
      if (!f.clientSeq || f.clientSeq !== sent.seq) return;
      if (!f.rejected) {
        if (text.value === sent.text) {
          text.value = "";
          keep("");
          measure();
        }
        if (onDraftSent) {
          const cb = onDraftSent;
          onDraftSent = undefined;
          cb();
        }
        const outcome = sent.steerNow && f.result && typeof f.result === "object" ? steerNowOutcome(f.result as Record<string, string>, nameOf) : undefined;
        if (outcome) say(...outcome);
      }
      sent = { seq: 0, text: "", steerNow: false };
      sync();
    },
    // observe reads every event: this human's steers, then their receipts. live is false for
    // the history the page loaded, whose receipts are old news.
    observe(e: RoomEvent, live: boolean) {
      const p = e.payload ?? {};
      if (e.type === "message" && p.delivery === "steering" && e.actor.id === you.principal) mine.add(e.seq);
      if (!live || e.type !== "state_changed" || !mine.has(p.ref)) return;
      if (p.kind === "undeliverable") say("error", `Your steer #${p.ref} was not delivered: ${undelivered(p.code)}. Queue it for the next run instead.`);
      else if (p.kind === "delivered") say("ok", `Your steer #${p.ref} reached the agent.`);
    },
    // A dropped socket leaves no ack to wait for (PendingActs says the act may be lost):
    // Send comes back with the connection.
    setLive(on: boolean) {
      live = on;
      if (!on) sent = { seq: 0, text: "", steerNow: false };
      sync();
    },
    // prefillGuide populates and focuses the Guide agent textarea (used by ?steer= drafts and
    // Team's "Use as agent note") without auto-sending; onSent runs once the next accepted send completes.
    prefillGuide(draftText: string, onSent?: () => void) {
      text.value = draftText;
      keep(draftText);
      onDraftSent = onSent;
      measure();
      text.scrollIntoView?.({ block: "nearest" });
      text.focus();
    },
    showSteerNotice(tone: "ok" | "queued" | "error", words: string) {
      say(tone, words);
    },
  };
}

// mountComposer aliases mountGuideComposer for existing callers and tests.
export const mountComposer = mountGuideComposer;
