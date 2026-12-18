// SPDX-License-Identifier: Apache-2.0

import type { Frame, Snapshot } from "./conn";
import { icon } from "./icons";
import type { RoomState } from "./room-state";
import type { Summary } from "./summary";

// Human copy for an ack's rejected reason (docs/reference/api.md, Actions).
const rejections: Record<string, string> = {
  not_permitted: "Not allowed: your role in this room, or this client, does not permit it; or the factory refused you a run.",
  stale_epoch: "Someone else holds the driver token now. The page shows the new holder; try again if it still applies.",
  rate_limited: "Too many actions at once (10 a second), or forks (3, then one a minute). Wait and retry.",
  no_running_run: "No run is running, so there is nothing to steer or interrupt. Queue it for the next run instead.",
  room_busy: "A run is already running here, or one was just requested and has not joined yet.",
  reviewer_needs_pr: "A reviewer needs a pull request: give its URL, since no agent handoff or verdict names one.",
  over_budget: "The factory refused the run: you are over your budget.",
  factory_unavailable: "The run could not be requested right now. Retry.",
  bad_action: "The broker refused the request as malformed. Check the fields: a give goes to a member who can drive, or to the room's system holder.",
  not_queued: "That message was already delivered or removed.",
  sealed: "This room is sealed: it takes no more actions, and only its owner or an admin may fork it.",
  conflict: "The room changed at the same moment. Retry.",
  log_unavailable: "The room's log is unavailable right now. Retry.",
  already_decided: "Another approver decided first.",
  approval_expired: "The request expired before your decision reached the broker. The agent was told no.",
  four_eyes: "This room needs an approver who did not prompt the turn.",
  access_unverified: "GitHub could not confirm you write to this room's repository, which a protected-path push needs. Retry.",
  too_large: "Forking here copies over 5,000 events or 32 MiB. Fork from an earlier message.",
  not_maintainer: "Only the task's owner or a maintainer of its repository, with write on it, cancels it.",
  not_linked: "Your account is not linked to GitHub: link it, then retry.",
  not_running: "The task has already ended.",
  not_escalated: "The task is not waiting for a retry.",
  no_deeper_workflow: "This task has no deeper workflow to step up to.",
  deeper_over_cap: "Stepping up costs more than the cost confirmed for this task. To run the deeper workflow, start the task again with it (New task, or maku start --workflow <name>), which confirms its higher cost.",
  task_cap_holds: "The task's cap leaves less than a whole run, so a retry would only stop again: raise the cap on a new task.",
  unknown_task: "The factory has no task for this room.",
  act_not_enabled: "This action is not enabled on this broker.",
  steer_cap: "You have reached the steer limit for this run (10). Your note was queued for the next run instead.",
  unsigned_steer_disabled: "Live steering from chat requires a signed transport.",
};

// The element id of an approval's card in the needs-you panel: the broker's
// <room>#<approvalId> link lands here.
export const approvalAnchor = (approvalId: string) => `approval-${approvalId}`;

export function rejection(reason: string): string {
  return rejections[reason] ?? `Refused: ${reason}`;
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

// shortPrincipal keeps the kind and the first four characters of a long id; show the full
// id as the element's title beside it (principalSpan).
export function shortPrincipal(p: string): string {
  const i = p.indexOf(":");
  const id = p.slice(i + 1);
  return id.length > 8 ? `${p.slice(0, i + 1)}${id.slice(0, 4)}…` : p;
}

// principalSpan is a principal as the page shows one: short, the full id as its title.
export function principalSpan(p: string, cls = "principal"): HTMLSpanElement {
  const s = el("span", { className: cls, textContent: shortPrincipal(p) });
  if (s.textContent !== p) s.title = p;
  return s;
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

// claimText is a run's rendered AgentRun as the owner applies it, before SP3 (ruling P14).
// JSON escapes every newline in a string, so no line of it can be a bare EOF.
export function claimText(result: unknown): string {
  return `# Before SP3 the owner creates the run (C3):\nkubectl create -f - <<'EOF'\n${JSON.stringify(result, null, 2)}\nEOF`;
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
  const when = isNaN(due.getTime()) ? "?" : due.toDateString() === new Date().toDateString() ? due.toLocaleTimeString() : due.toLocaleString();
  const command = (a.action as { command?: unknown } | null)?.command;
  const json = el("details", { className: "approval-json" });
  json.append(el("summary", { textContent: "action" }), el("pre", { textContent: JSON.stringify(a.action ?? null, null, 2) }));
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

// renderFetchError is a failed load's message beside Retry: the one error idiom of the settings,
// Routines and Learning pages. The message is the caller's, set as text.
export function renderFetchError(message: string, onRetry: () => void): HTMLElement {
  const box = el("div", { className: "fetch-error" });
  const p = el("p", { className: "notice", textContent: message });
  p.setAttribute("role", "alert");
  box.append(p, button("Retry", "retry", onRetry));
  return box;
}

// A confirm button's span, with disarm: whoever hides it puts the ask back.
export type Confirm = HTMLSpanElement & { disarm(): void };

// confirmButton is a destructive act's button: the first click asks ("confirm: label")
// beside a cancel, the second does it. The ask goes back after 10 s, on cancel, or on
// disarm (the control was hidden), so a stale confirm never fires on a stray click. ready,
// when given, is checked before the ask: false keeps the button unarmed. The span is a
// polite live region: the ask is announced.
export function confirmButton(label: string, act: string, onConfirm: () => void, ready: () => boolean = () => true): Confirm {
  const span = el("span", { className: "confirm" });
  span.setAttribute("aria-live", "polite");
  const cancel = button("cancel", `${act}-cancel`, () => { reset(); main.focus(); });
  let timer: ReturnType<typeof setTimeout> | undefined;
  const reset = () => {
    const focused = document.activeElement === cancel; // the cancel goes: its focus moves to the button
    clearTimeout(timer);
    timer = undefined;
    main.textContent = label;
    cancel.remove();
    if (focused) main.focus();
  };
  const main = button(label, act, () => {
    if (timer === undefined) {
      if (!ready()) return;
      main.textContent = `confirm: ${label}`;
      main.after(cancel);
      timer = setTimeout(reset, confirmFor);
      return;
    }
    reset();
    onConfirm();
  });
  main.classList.add("destructive");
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
// room's own Closed and Sealed.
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
  const discard = named(el("input", { type: "checkbox", name: "stopDiscard" }),
    "Discard PR, branch and issue (closes pull request, deletes agent branch and closes issue as not planned)");
  const discardLabel = el("label", { className: "stop-discard" });
  discardLabel.append(discard, " Discard PR, branch and issue");
  const cancel = button("cancel", "stop_task-cancel", () => { reset(); main.focus(); });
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
  const main = button("Stop", "stop_task", () => {
    if (timer === undefined) {
      main.textContent = "confirm: Stop";
      main.after(discardLabel, cancel);
      timer = setTimeout(reset, confirmFor);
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
      refresh();
    },
    disarm,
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
  advanced.append(el("summary", { textContent: "advanced" }), labelled("Egress allow-lists (comma-separated)", egress));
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
  const copyLive = el("span", { className: "sr-only cli-live copy-live" });
  copyLive.setAttribute("role", "status");
  copyLive.setAttribute("aria-live", "polite");
  let copyTimer: ReturnType<typeof setTimeout> | undefined;
  const copyBtn = button("Copy", "copy", () => {
    void navigator.clipboard?.writeText(claim.textContent ?? "").then(() => {
      clearTimeout(copyTimer);
      copyBtn.textContent = "Copied";
      copyLive.textContent = "Copied command";
      copyTimer = setTimeout(() => {
        copyBtn.textContent = "Copy";
        if (copyLive.textContent === "Copied command") copyLive.textContent = "";
      }, 2000);
    }, () => {});
  });
  manifest.append(claim, copyBtn, copyLive);
  run.append(hand, manifest);

  // Driver: the fields stay mounted and toggle hidden: a refresh never takes the
  // focus or the text of a field the human is in (R10).
  const drv = group("group-driver", "Driver");
  const holder = el("span", { className: "driver-holder" });
  const giveTo = named(el("input", { name: "giveTo", spellcheck: false, autocomplete: "off" }), "Give to (the driver token, to human:<sub> or system:factory)");
  const giveLabel = labelled("Give to", giveTo);
  const give = button("Give", "driver_give", () => {
    const to = giveTo.value.trim();
    if (to && send({ kind: "driver_give", to })) giveTo.value = "";
  });
  const interrupt = confirmButton("interrupt", "interrupt", () => send({ kind: "interrupt" }));
  const request = button("Request driver token", "driver_request", () => send({ kind: "driver_request" }));
  const takeReason = named(el("input", { name: "takeReason", maxLength: 256 }), "Why take it (the driver token)");
  const takeLabel = labelled("Why take it", takeReason);
  // The reason is checked before the ask: a confirm with nothing to send is no confirm.
  const take = confirmButton("take", "driver_take", () => {
    const reason = takeReason.value.trim();
    if (reason && send({ kind: "driver_take", reason })) takeReason.value = "";
  }, () => {
    if (takeReason.value.trim()) return true;
    say("Say why you take the driver token.");
    return false;
  });
  const driver = el("div", { className: "driver" });
  driver.append(holder, giveLabel, give, interrupt, request, takeLabel, take);
  drv.append(driver);
  const renderDriver = () => {
    holder.replaceChildren("driver: ", isDriver() ? "you" : principalSpan(state.driver));
    for (const e of [giveLabel, give, interrupt]) e.hidden = !isDriver();
    request.hidden = isDriver();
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
      li.append(`#${q.ref} `, principalSpan(q.author), el("span", { textContent: `: ${q.text}` }));
      if (edit) {
        const editBtn = button("Edit", "edit_queued", () => {
          if (li.querySelector("form.queue-edit")) return;
          const form = el("form", { className: "queue-edit" });
          const input = el("textarea", { name: "text", rows: 2 });
          input.value = q.text;
          const save = button("Save", "replace_queued", () => {});
          save.type = "submit";
          const cancel = button("Cancel", "cancel_edit_queued", () => {
            form.remove();
            editBtn.hidden = false;
          });
          form.onsubmit = (e) => {
            e.preventDefault();
            const text = input.value.trim();
            if (!text) return;
            send({ kind: "replace_queued", ref: q.ref, text });
            form.remove();
            editBtn.hidden = false;
          };
          form.append(input, save, cancel);
          editBtn.hidden = true;
          li.append(form);
          input.focus();
        });
        li.append(editBtn);
      }
      if (remove) li.append(button("Remove", "remove_queued", () => send({ kind: "remove_queued", ref: q.ref })));
      if (promote) li.append(confirmButton("steer now", "promote_queued", () => send({ kind: "promote_queued", ref: q.ref })));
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
  const invitee = named(el("input", { name: "invitee", spellcheck: false, autocomplete: "off" }), "Invite (a member, human:<sub>)");
  const memberRole = select("memberRole", "as (the invited member's role)", [["watcher", "watcher"], ["collaborator", "collaborator"], ["owner", "owner"]]);
  memberRole.value = "collaborator";
  const approver = named(el("input", { name: "inviteApprover", type: "checkbox" }), "approver (may decide approvals)");
  const approverLabel = el("label", { textContent: " approver" });
  approverLabel.prepend(approver);
  let invited = { seq: 0, who: "" };
  const invite = () => {
    const principal = invitee.value.trim();
    if (!principal) return;
    invited = { seq: send({ kind: "invite", principal, memberRole: memberRole.value, approver: approver.checked }), who: invitee.value };
  };
  inviteForm.append(labelled("Invite", invitee), labelled("as", memberRole), approverLabel, button("Invite", "invite", invite));
  inviteForm.onsubmit = (e) => { e.preventDefault(); invite(); };
  // Closing seals the room for good: it asks first.
  const closer = confirmButton("close room", "close", () => send({ kind: "close" }));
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
          li.append(principalSpan(m.principal), rest);
          return li;
        } };
      }));
      // A confirm armed and then hidden (by the token moving, a seal, a role change) asks again.
      for (const c of [interrupt, take, closer, ...queue.querySelectorAll<Confirm>(".confirm")]) if (hiddenWithin(c, root)) c.disarm();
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

// The three places a message can go, the room first: it prompts no agent (R09). Each
// says what it does in the hint line once chosen.
const deliveries: [value: string, label: string, hint: string][] = [
  ["none", "Room", "Posted to the room; no agent is prompted."],
  ["queued", "Queue", "Queued for the next run's brief."],
  ["steering", "Steer", "Sent to the running agent now."],
];

// mountComposer renders the dock's composer into root: the text and Send, then where it
// goes (a segmented radio group), the hint for that choice, and the notice. The text
// stays until its own ack accepts it: a rejected message is not lost. setLive disables
// Send while the socket is down and hides nothing, so the draft stays in view; a sealed
// room hides the composer, and a watcher has none. Ctrl or Cmd with Enter sends; Enter
// alone is a new line, so a multi-line message is never sent half-typed.
export function mountComposer(root: HTMLElement, conn: Sender, state: RoomState, you: Snapshot["you"]) {
  const isDriver = () => state.driver === you.principal;
  const isSystemDriver = () => state.driver.startsWith("system:");
  const canSteerNow = () => !state.sealed && state.running() && isSystemDriver() && you.role !== "watcher";
  const text = named(el("textarea", { name: "text", maxLength: 16384, rows: 2, placeholder: "Message the room…" }), "message to the room");
  const group = el("fieldset", { className: "delivery" });
  group.append(el("legend", { textContent: "Deliver to" }));
  const radios = new Map<string, HTMLInputElement>();
  for (const [value, label] of deliveries) {
    const r = named(el("input", { type: "radio", name: "delivery", value, checked: value === "none" }), label);
    r.setAttribute("aria-describedby", "delivery-notice delivery-hint");
    radios.set(value, r);
    const l = el("label", { className: "seg" });
    l.append(r, el("span", { textContent: label }));
    group.append(l);
  }
  const steering = radios.get("steering")!;
  const chosen = () => [...radios.values()].find((r) => r.checked)?.value ?? "";
  const hint = el("span", { id: "delivery-hint", className: "hint" });
  const showHint = () => { hint.textContent = deliveries.find(([v]) => v === chosen())?.[2] ?? ""; };
  const fourEyes = el("span", { className: "hint four-eyes-notice", hidden: true, textContent: "You will not be able to approve this run's push." });
  const showFourEyes = () => { fourEyes.hidden = state.sealed || !(canSteerNow() || (steering.checked && !steering.disabled)); };
  const choose = "You no longer hold the driver token: choose where this message goes.";
  const noRun = "No run is on now, so no agent to steer: choose where this message goes.";
  // The notice sits beside the group it is about, so the page's act notice keeps its own.
  const notice = el("span", { id: "delivery-notice", className: "notice" });
  notice.setAttribute("role", "status");
  notice.setAttribute("aria-live", "polite");
  group.onchange = () => { notice.textContent = ""; showHint(); showFourEyes(); };
  let sent = { seq: 0, text: "", steerNow: false };
  const sendBtn = button("Send", "message", () => {
    if (!text.value.trim()) return;
    const delivery = chosen();
    if (!delivery) { notice.textContent = choose; return; }
    sent = { seq: act(conn, state, { kind: "message", text: text.value, delivery }), text: text.value, steerNow: false };
    if (sent.seq) notice.textContent = ""; // a send that went out supersedes the notice
  });
  sendBtn.classList.add("primary", "send");
  sendBtn.append(icon("send"));
  const steerNowBtn = button("Steer now", "steer_now", () => {
    if (!text.value.trim()) return;
    sent = { seq: act(conn, state, { kind: "steer_now", text: text.value }), text: text.value, steerNow: true };
    if (sent.seq) notice.textContent = "";
  });
  steerNowBtn.classList.add("steer-now");
  steerNowBtn.hidden = true;
  text.onkeydown = (e) => {
    if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) {
      e.preventDefault();
      sendBtn.click();
    }
  };
  const steerCue = el("span", { className: "hint steer-cue", hidden: true, textContent: "Steer requires the driver token (Session › Driver)." });
  const write = el("div", { className: "composer-write" });
  write.append(text, sendBtn, steerNowBtn);
  const row = el("div", { className: "composer-row" });
  row.append(group, hint, notice, fourEyes, steerCue, el("span", { className: "hint keys", textContent: "Ctrl+Enter to send" }));
  root.replaceChildren(write, row);
  showHint();
  return {
    refresh() {
      // Steering needs the token and an agent present now (Q2): with no run it is not offered.
      const label = steering.closest("label")!;
      label.hidden = !state.running();
      steering.disabled = !isDriver() || label.hidden;
      const steerBlocked = !label.hidden && !isDriver() && !isSystemDriver();
      const blockedReason = steerBlocked
        ? "Only the driver can steer the running agent — request the driver token under Session › Driver."
        : "";
      label.title = blockedReason;
      steering.title = blockedReason;
      steerCue.hidden = !steerBlocked;
      steerNowBtn.hidden = !canSteerNow();
      // A lost token or an ended run picks no other delivery for the human: both prompt or
      // skip an agent the human meant to reach (R09, reversing review 4.5 I3). The draft stays.
      if (steering.disabled && steering.checked) {
        steering.checked = false;
        showHint();
        notice.textContent = isDriver() ? noRun : choose;
      }
      showFourEyes();
      root.hidden = you.role === "watcher";
      write.hidden = row.hidden = state.sealed;
    },
    onAck(f: Frame) {
      if (!f.rejected && f.clientSeq && f.clientSeq === sent.seq) {
        if (text.value === sent.text) text.value = "";
        if (sent.steerNow && f.result && typeof f.result === "object") {
          const res = f.result as { result?: string; reason?: string };
          if (res.result === "delivered") notice.textContent = "Delivered to the running agent.";
          else if (res.result === "queued") {
            notice.textContent = res.reason === "steer_cap"
              ? "Steer limit reached for this run — queued for the next run instead."
              : "Queued for the next run.";
          }
        }
      }
    },
    setLive(live: boolean) { sendBtn.disabled = !live; steerNowBtn.disabled = !live; },
  };
}
