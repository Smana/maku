import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Frame, Snapshot } from "../src/conn";
import { confirmButton, hasControls, mountComposer, mountControls, mountGuideComposer, mountStartAnyway, mountStop, rejection, stopStallAfter, takeNote } from "../src/controls";
import { RoomState } from "../src/room-state";
import { newRoomForm } from "../src/view";

type You = Snapshot["you"];
const shown = (e: Element) => !e.closest("[hidden]");
const you = (principal: string, role: string): You => ({ principal, role, approver: false, driver: false, webUI: true });

function setup(who: You, driver = "human:a", epoch = 4) {
  const sent: Record<string, any>[] = [];
  const notices: string[] = [];
  const conn = { send: (f: Record<string, unknown>) => { sent.push(f); return true; } };
  const state = new RoomState(driver, epoch);
  // The controls' section and the page's dock, as room.ts mounts them.
  const root = document.createElement("section");
  const dock = document.createElement("footer");
  const wrap = document.createElement("div");
  wrap.append(root, dock);
  const ctl = mountControls(root, conn, state, who, (t) => notices.push(t));
  const composer = mountComposer(dock, conn, state, who);
  const controls = {
    ...ctl,
    refresh() { ctl.refresh(); composer.refresh(); },
    onAck(f: Frame) { ctl.onAck(f); composer.onAck(f); },
  };
  controls.refresh();
  // A button counts when the human can see it: sections toggle hidden (R10).
  const btn = (act: string) => [...wrap.querySelectorAll<HTMLButtonElement>(`button[data-act="${act}"]`)].find(shown) ?? null;
  const field = <T extends HTMLElement>(name: string) => wrap.querySelector<T>(`[name="${name}"]`)!;
  const deliveryNotice = () => dock.querySelector("#delivery-notice")!.textContent;
  const radio = (value: string) => dock.querySelector<HTMLInputElement>(`input[name="delivery"][value="${value}"]`)!;
  const delivery = () => dock.querySelector<HTMLInputElement>('input[name="delivery"]:checked')?.value ?? "";
  // pick checks a delivery as a click would: the group hears the change.
  const pick = (value: string) => { radio(value).checked = true; radio(value).dispatchEvent(new Event("change", { bubbles: true })); };
  return { sent, notices, state, root, dock, wrap, controls, composer, btn, field, deliveryNotice, radio, delivery, pick, acts: () => sent.map((f) => f.action) };
}
const mountOwner = () => setup(you("human:a", "owner"));

const queued = (seq: number, author: string, text: string) => ({ v: 1, id: String(seq), seq, roomId: "3kq7x2ma",
  actor: { kind: "human", id: author }, type: "message", origin: "client", ts: "2026-09-27T10:00:00Z", redactions: [],
  payload: { kind: "chat", text, delivery: "queued" } });
const ev = (seq: number, type: string, payload: unknown) => ({ ...queued(seq, "human:a", ""), type, payload });

describe("mountControls", () => {
  it("lets an owner invite a member, with a role and the approver flag", () => {
    const c = setup(you("human:o", "owner"));
    c.btn("invite")!.click(); // nobody named: nothing sent
    expect(c.sent).toHaveLength(0);
    c.field<HTMLInputElement>("invitee").value = "human:new@ogenki.io";
    c.field<HTMLSelectElement>("memberRole").value = "collaborator";
    c.field<HTMLInputElement>("inviteApprover").checked = true;
    c.btn("invite")!.click();
    expect(c.acts()).toEqual([{ kind: "invite", principal: "human:new@ogenki.io", memberRole: "collaborator", approver: true }]);
    expect(c.field<HTMLInputElement>("invitee").value).toBe("human:new@ogenki.io"); // cleared by its ack, not before
    c.controls.onAck({ type: "ack", clientSeq: c.sent[0].clientSeq, seq: 5 });
    expect(c.field<HTMLInputElement>("invitee").value).toBe("");
  });

  it("blames no one cap when a deeper run does not fit", () => {
    expect(rejection("deeper_over_cap")).toContain("task's cap");
    expect(rejection("deeper_over_cap")).toContain("maku start --workflow");
    expect(rejection("deeper_over_cap")).not.toContain("confirmed");
  });

  it("hints @github-login on the invite field and accepts @github-login alongside human:<sub>", () => {
    const c = setup(you("human:o", "owner"));
    const input = c.field<HTMLInputElement>("invitee");
    expect(input.closest("label")?.textContent).toContain("@github-login");
    expect(input.getAttribute("aria-label")).toContain("@github-login");
    expect(input.getAttribute("aria-label")).toContain("human:<sub>");
    const descId = input.getAttribute("aria-describedby")!;
    expect(descId).toBeTruthy();
    const hint = c.root.querySelector(`#${descId}`);
    expect(hint?.textContent).toContain("@github-login");
    expect(hint?.textContent).toContain("human:<sub>");

    input.value = "@bob";
    c.btn("invite")!.click();
    expect(c.acts()).toEqual([{ kind: "invite", principal: "@bob", memberRole: "collaborator", approver: false }]);
    c.controls.onAck({ type: "ack", clientSeq: c.sent[0].clientSeq, seq: 6 });
    expect(input.value).toBe("");
    expect(rejection("not_linked", "invite")).toContain("GitHub");
    expect(rejection("not_linked", "invite")).toContain("human:<sub>");
    expect(rejection("access_unverified", "invite")).toContain("GitHub");
    expect(rejection("access_unverified", "invite")).not.toMatch(/protected-path push/);
  });

  it("closes the room after a confirmation, and only for an owner", () => {
    const c = setup(you("human:o", "owner"));
    c.btn("close")!.click();
    expect(c.sent).toHaveLength(0); // the first click asks
    c.btn("close")!.click();
    expect(c.acts()).toEqual([{ kind: "close" }]);
  });

  it("offers neither invite nor close to anyone but an owner, nor in a sealed room", () => {
    for (const role of ["collaborator", "watcher"]) {
      const c = setup(you("human:c", role));
      expect(c.btn("invite")).toBeNull();
      expect(c.btn("close")).toBeNull();
    }
    const o = setup(you("human:o", "owner"));
    o.state.sealed = true;
    o.controls.refresh();
    expect(o.btn("invite")).toBeNull();
    expect(o.btn("close")).toBeNull();
  });

  it("sends the composer's text with its delivery and the epoch it was decided on", () => {
    const c = setup(you("human:a", "owner"));
    c.state.apply({ ...queued(0, "system:room-broker", ""), type: "participant", payload: { principal: "agent:r1", change: "joined" } });
    c.controls.refresh();
    c.field<HTMLTextAreaElement>("text").value = "look at the flaky test";
    c.pick("now");
    c.btn("message")!.click();
    expect(c.sent[0]).toMatchObject({ type: "act", driverEpoch: 4,
      action: { kind: "message", text: "look at the flaky test", delivery: "steering" } });
    const seq = c.sent[0].clientSeq;
    expect(seq).toBeGreaterThan(0);
    const text = c.field<HTMLTextAreaElement>("text");
    // The text waits for its own ack (review 4.5 M1): a rejection keeps it.
    expect(text.value).toBe("look at the flaky test");
    c.controls.onAck({ type: "ack", clientSeq: seq, rejected: "stale_epoch" });
    expect(text.value).toBe("look at the flaky test");
    c.btn("message")!.click(); // sent again once refused
    const again = c.sent[1].clientSeq;
    c.controls.onAck({ type: "ack", clientSeq: again + 100, seq: 9 }); // another act's
    expect(text.value).toBe("look at the flaky test");
    c.controls.onAck({ type: "ack", clientSeq: again, seq: 9 });
    expect(text.value).toBe("");
    c.btn("message")!.click(); // blank: nothing sent
    expect(c.sent).toHaveLength(2);
    // Text edited while its ack was in flight is the human's next message: kept.
    text.value = "first";
    c.btn("message")!.click();
    text.value = "second, typed meanwhile";
    c.controls.onAck({ type: "ack", clientSeq: c.sent[2].clientSeq, seq: 10 });
    expect(text.value).toBe("second, typed meanwhile");
  });

  it("handles human driver handoff cleanly without disabled radios", () => {
    const c = setup(you("human:b", "collaborator"));
    c.state.apply({ ...queued(0, "system:room-broker", ""), type: "participant", payload: { principal: "agent:r1", change: "joined" } });
    c.controls.refresh();
    // Another human (human:a) holds the token: Now (next step) is hidden, replaced by inline cue naming human:a, no disabled radios.
    expect(shown(c.radio("now"))).toBe(false);
    expect([...c.dock.querySelectorAll<HTMLInputElement>('input[name="delivery"]')].every((r) => !r.disabled)).toBe(true);
    const cue = c.dock.querySelector<HTMLElement>(".steer-cue")!;
    expect(cue.hidden).toBe(false);
    expect(cue.textContent).toMatch(/^a drives this room/);
    c.field<HTMLTextAreaElement>("text").value = "queue for holder";
    c.btn("message")!.click();
    expect(c.acts()).toEqual([{ kind: "steer_now", text: "queue for holder" }]);
    c.controls.onAck({ type: "ack", clientSeq: c.sent[0].clientSeq, seq: 1, result: { result: "queued", holder: "human:a", ref: 1 } });

    // Viewer receives driver token: Now (next step) appears as default and sends steering.
    c.state.apply({ ...queued(2, "human:a", ""), type: "driver", payload: { from: "human:a", to: "human:b", epoch: 5, reason: "given" } });
    c.controls.refresh();
    expect(shown(c.radio("now"))).toBe(true);
    expect(c.delivery()).toBe("now");
    expect(cue.hidden).toBe(true);
    c.field<HTMLTextAreaElement>("text").value = "steer directly";
    c.btn("message")!.click();
    expect(c.acts().at(-1)).toEqual({ kind: "message", text: "steer directly", delivery: "steering" });

    // Losing the token to human:c keeps the draft, hides Now (next step), names human:c, and sends steer_now.
    c.field<HTMLTextAreaElement>("text").value = "steer this";
    c.state.apply({ ...queued(3, "human:a", ""), type: "driver", payload: { from: "human:b", to: "human:c", epoch: 6, reason: "given" } });
    c.controls.refresh();
    expect(shown(c.radio("now"))).toBe(false);
    expect(cue.hidden).toBe(false);
    expect(cue.textContent).toMatch(/^c drives this room/);
    expect(c.field<HTMLTextAreaElement>("text").value).toBe("steer this");
    expect(c.deliveryNotice()).toContain("your note for c.");
    expect(c.notices).toEqual([]);
  });

  // Two-mode Guide agent bar: no Room radio, only Now (next step) and Next run.
  it("offers only Now (next step) and Next run with no Room delivery radio", () => {
    const c = setup(you("human:a", "owner"));
    expect(c.dock.querySelector('input[name="delivery"][value="none"]')).toBeNull();
    expect(c.dock.querySelector('input[name="delivery"][value="steering"]')).toBeNull();
    const choices = [...c.dock.querySelectorAll<HTMLInputElement>('input[name="delivery"]')];
    expect(choices.map((r) => [r.value, r.closest("label")!.textContent])).toEqual([["now", "Now (next step)"], ["queued", "Next run"]]);
    // Idle: Next run is the only choice, so none is offered; no disabled radio.
    expect(shown(c.radio("now"))).toBe(false);
    expect(shown(c.radio("queued"))).toBe(false);
    expect(c.delivery()).toBe("queued");
    expect(choices.every((r) => !r.disabled)).toBe(true);
    const hint = () => c.dock.querySelector("#delivery-hint")!.textContent;
    expect(hint()).toMatch(/^Added to the next run's brief, never a reviewer's/);
    // Live run joins: Now (next step) becomes visible and active by default.
    c.state.apply({ ...queued(0, "system:room-broker", ""), type: "participant", payload: { principal: "agent:r1", change: "joined" } });
    c.controls.refresh();
    expect(shown(c.radio("now"))).toBe(true);
    expect(c.delivery()).toBe("now");
    expect(hint()).toMatch(/^Reaches the running agent at its next step/);
    c.pick("queued");
    expect(hint()).toMatch(/^Added to the next run's brief, never a reviewer's/);
  });

  it("shows the queue as text, with remove for its author and steer for the driver", () => {
    const hostile = '<img src=x onerror="alert(1)"> **bold**';
    const c = setup(you("human:b", "collaborator"));
    c.state.apply(queued(7, "human:b", hostile));
    c.state.apply(queued(8, "human:c", "someone else's"));
    c.controls.refresh();
    const items = [...c.root.querySelectorAll("ul.queue li")];
    expect(items).toHaveLength(2);
    expect(c.root.querySelector("img")).toBeNull();
    expect(items[0].textContent).toContain(hostile);
    expect(items[0].querySelector('[data-act="remove_queued"]')).not.toBeNull();
    expect(items[0].querySelector('[data-act="edit_queued"]')).not.toBeNull();
    expect(items[1].querySelector('[data-act="remove_queued"]')).toBeNull();
    expect(items[1].querySelector('[data-act="edit_queued"]')).toBeNull();
    expect(c.root.querySelector('[data-act="promote_queued"]')).toBeNull();
    items[0].querySelector<HTMLButtonElement>('[data-act="edit_queued"]')!.click();
    const form = items[0].querySelector<HTMLFormElement>("form.queue-edit")!;
    const area = form.querySelector<HTMLTextAreaElement>("textarea")!;
    expect(area.value).toBe(hostile);
    area.value = "fixed note";
    form.dispatchEvent(new Event("submit", { cancelable: true }));
    items[0].querySelector<HTMLButtonElement>('[data-act="remove_queued"]')!.click();
    expect(c.acts()).toEqual([{ kind: "replace_queued", ref: 7, text: "fixed note" }, { kind: "remove_queued", ref: 7 }]);

    const d = setup(you("human:a", "owner"));
    d.state.apply(queued(8, "human:c", "promote me"));
    d.controls.refresh();
    expect(d.btn("edit_queued")).toBeNull(); // the driver may remove, never edit, another's note
    d.btn("promote_queued")!.click(); // steer now asks first: it prompts the running agent
    expect(d.sent).toHaveLength(0);
    d.btn("promote_queued")!.click();
    d.btn("remove_queued")!.click(); // the driver removes anyone's
    expect(d.acts()).toEqual([{ kind: "promote_queued", ref: 8 }, { kind: "remove_queued", ref: 8 }]);
  });

  it("labels queue-edit textarea, restores focus on save/cancel, and labels each Remove button by ref", () => {
    const c = setup(you("human:b", "collaborator"));
    c.state.apply(queued(7, "human:b", "first draft"));
    c.state.apply(queued(9, "human:b", "second draft"));
    c.controls.refresh();
    document.body.append(c.wrap);
    try {
      const items = [...c.root.querySelectorAll("ul.queue li")];
      const remove0 = items[0].querySelector<HTMLButtonElement>('[data-act="remove_queued"]')!;
      const remove1 = items[1].querySelector<HTMLButtonElement>('[data-act="remove_queued"]')!;
      expect(remove0.textContent).toBe("Remove");
      expect(remove0.getAttribute("aria-label")).toBe("Remove queued instruction #7");
      expect(remove1.getAttribute("aria-label")).toBe("Remove queued instruction #9");

      const editBtn = items[0].querySelector<HTMLButtonElement>('[data-act="edit_queued"]')!;
      editBtn.click();
      const form = items[0].querySelector<HTMLFormElement>("form.queue-edit")!;
      const area = form.querySelector<HTMLTextAreaElement>('textarea[name="text"]')!;
      expect(area.getAttribute("aria-label")).toBe("Edit queued instruction");
      expect(document.activeElement).toBe(area);

      // Cancel closes the inline form and restores focus to Edit.
      form.querySelector<HTMLButtonElement>('[data-act="cancel_edit_queued"]')!.click();
      expect(items[0].querySelector("form.queue-edit")).toBeNull();
      expect(editBtn.hidden).toBe(false);
      expect(document.activeElement).toBe(editBtn);

      // Submitting empty text keeps the form open and focuses the textarea.
      editBtn.click();
      const form2 = items[0].querySelector<HTMLFormElement>("form.queue-edit")!;
      const area2 = form2.querySelector<HTMLTextAreaElement>('textarea[name="text"]')!;
      area2.value = "   ";
      form2.querySelector<HTMLButtonElement>('[data-act="replace_queued"]')!.focus();
      form2.dispatchEvent(new Event("submit", { cancelable: true }));
      expect(items[0].querySelector("form.queue-edit")).toBe(form2);
      expect(document.activeElement).toBe(area2);
      expect(c.acts()).toEqual([]);

      // Saving closes the form and restores focus to Edit.
      area2.value = "updated draft";
      form2.dispatchEvent(new Event("submit", { cancelable: true }));
      expect(items[0].querySelector("form.queue-edit")).toBeNull();
      expect(editBtn.hidden).toBe(false);
      expect(document.activeElement).toBe(editBtn);
      expect(c.acts()).toEqual([{ kind: "replace_queued", ref: 7, text: "updated draft" }]);
    } finally {
      c.wrap.remove();
    }
  });

  it("focuses empty inputs on submit for give, take over and invite, and sets autocomplete off on takeReason", () => {
    const driver = setup(you("human:a", "owner"));
    document.body.append(driver.wrap);
    try {
      const giveTo = driver.field<HTMLInputElement>("giveTo");
      driver.btn("driver_give")!.click();
      expect(document.activeElement).toBe(giveTo);

      const invitee = driver.field<HTMLInputElement>("invitee");
      driver.btn("invite")!.click();
      expect(document.activeElement).toBe(invitee);
    } finally {
      driver.wrap.remove();
    }

    const owner = setup(you("human:o", "owner"));
    document.body.append(owner.wrap);
    try {
      const takeReason = owner.field<HTMLInputElement>("takeReason");
      expect(takeReason.autocomplete).toBe("off");
      owner.btn("driver_take")!.click();
      expect(document.activeElement).toBe(takeReason);
      expect(owner.notices.at(-1)).toBe("Say why you take over.");
    } finally {
      owner.wrap.remove();
    }
  });

  // A sealed room answers every action sealed: its queue shows, with no actions (review 4.5 M3).
  it("offers no queue action in a sealed room", () => {
    const c = setup(you("human:a", "owner"));
    c.state.reset({ driver: "human:a", driverEpoch: 4, queue: [{ ref: 3, author: "human:a", text: "late" }], sealed: true }, 10);
    c.controls.refresh();
    expect(c.root.querySelector("ul.queue li")?.textContent).toContain("late");
    expect(c.btn("remove_queued")).toBeNull();
    expect(c.btn("promote_queued")).toBeNull();
  });

  it("gives the driver give and interrupt, and others a request", () => {
    const d = setup(you("human:a", "collaborator"));
    expect(d.btn("driver_request")).toBeNull();
    expect(d.btn("driver_take")).toBeNull();
    d.btn("driver_give")!.click(); // no target: nothing sent
    d.field<HTMLInputElement>("giveTo").value = " system:factory ";
    d.btn("driver_give")!.click();
    d.btn("interrupt")!.click(); // asks first
    expect(d.sent).toHaveLength(1);
    d.btn("interrupt")!.click();
    expect(d.acts()).toEqual([{ kind: "driver_give", to: "system:factory" }, { kind: "interrupt" }]);

    const o = setup(you("human:b", "collaborator"));
    expect(o.btn("driver_give")).toBeNull();
    expect(o.btn("interrupt")).toBeNull();
    expect(o.btn("driver_take")).toBeNull();
    o.btn("driver_request")!.click();
    expect(o.acts()).toEqual([{ kind: "driver_request" }]);
  });

  it("lets an owner take the token, with a reason", () => {
    const c = setup(you("human:o", "owner"));
    expect(c.btn("driver_request")).not.toBeNull(); // asking first is still open to an owner
    c.btn("driver_take")!.click(); // no reason given: it asks for one before it arms
    expect(c.notices.at(-1)).toBe("Say why you take over.");
    expect(c.btn("driver_take")!.textContent).toBe("Take over");
    expect(takeNote("system:factory")).toBe("The factory starts no new run of this task until you give the driver token back, here under Driver.");
    expect(takeNote("human:b", "lea")).toBe("@lea stops driving this room; give the driver token back here, under Driver.");
    expect(c.sent).toHaveLength(0);
    c.field<HTMLInputElement>("takeReason").value = "the driver is away";
    c.btn("driver_take")!.click();
    expect(c.sent).toHaveLength(0); // the first click asks
    c.btn("driver_take")!.click();
    expect(c.acts()).toEqual([{ kind: "driver_take", reason: "the driver is away" }]);
  });

  it("hands to a role, with a PR for a reviewer only and the egress profiles listed", () => {
    const c = setup(you("human:a", "collaborator"));
    const form = c.root.querySelector<HTMLFormElement>("form.hand")!;
    c.field<HTMLSelectElement>("role").value = "implementer";
    c.field<HTMLInputElement>("prUrl").value = "https://github.com/Smana/cloud-native-ref/pull/9";
    c.field<HTMLInputElement>("egress").value = "pypi, npm,,";
    form.dispatchEvent(new Event("submit", { cancelable: true }));
    c.field<HTMLSelectElement>("role").value = "reviewer";
    c.field<HTMLInputElement>("egress").value = "";
    form.dispatchEvent(new Event("submit", { cancelable: true }));
    expect(c.acts()).toEqual([
      { kind: "start_run", role: "implementer", egressProfiles: ["pypi", "npm"] },
      { kind: "start_run", role: "reviewer", prUrl: "https://github.com/Smana/cloud-native-ref/pull/9" },
    ]);
    // A collaborator who does not drive cannot start a run (policy StartRun).
    const o = setup(you("human:b", "collaborator"));
    expect(o.root.querySelector<HTMLElement>(".group-run")!.hidden).toBe(true);
  });

  it("shows the claim as a command to copy, copies only the command", async () => {
    vi.useFakeTimers();
    const writeText = vi.fn(() => Promise.resolve());
    Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
    try {
      const c = setup(you("human:a", "owner"));
      const box = c.root.querySelector<HTMLElement>(".manifest")!;
      expect(box.hidden).toBe(true); // nothing to show before a claim (review 4.5 I3)
      const claim = { apiVersion: "maku.ogenki.io/v1alpha1", kind: "AgentRun", metadata: { name: "a2b3c4d5" },
        spec: { task: { text: "line one\nEOF\n<script>x</script>" } } };
      c.controls.onAck({ type: "ack", clientSeq: 1, seq: 12, result: claim });
      expect(box.hidden).toBe(false);
      const pre = c.root.querySelector(".manifest pre")!;
      expect(pre.textContent).toMatch(/^# Apply this manifest to start the run:\nkubectl create -f - <<'EOF'\n\{/);
      expect(pre.textContent).toMatch(/\n\}\nEOF$/);
      // A line that is exactly EOF would end the heredoc early: JSON escapes the newline.
      expect(pre.textContent!.split("\n").filter((l) => l === "EOF")).toHaveLength(1);
      expect(c.root.querySelector("script")).toBeNull();
      const copyBtn = c.root.querySelector<HTMLButtonElement>(".manifest button")!;
      expect(copyBtn.textContent).toBe("Copy");
      copyBtn.click();
      expect(writeText).toHaveBeenCalledWith(pre.textContent);
      await vi.advanceTimersByTimeAsync(0);
      expect(copyBtn.textContent).toBe("Copied");
      await vi.advanceTimersByTimeAsync(2000);
      expect(copyBtn.textContent).toBe("Copy");
      c.controls.showResult(undefined); // a factory run returns no claim
      expect(pre.textContent).toMatch(/kubectl create/);
      expect(box.hidden).toBe(false);
    } finally {
      Reflect.deleteProperty(navigator, "clipboard");
      vi.useRealTimers();
    }
  });

  it("disables spellcheck and autocomplete on technical inputs and names the human driver inline", () => {
    const c = setup(you("human:b", "owner")); // human:a drives, human:b does not
    for (const name of ["prUrl", "egress", "giveTo", "invitee"]) {
      const inp = c.field<HTMLInputElement>(name);
      expect(inp.spellcheck, name).toBe(false);
      expect(inp.autocomplete, name).toBe("off");
    }
    c.state.apply({ ...queued(0, "system:room-broker", ""), type: "participant", payload: { principal: "agent:r1", change: "joined" } });
    c.controls.refresh();
    const cue = c.dock.querySelector<HTMLElement>(".steer-cue")!;
    expect(shown(c.radio("now"))).toBe(false);
    expect(cue.hidden).toBe(false);
    expect(cue.textContent).toMatch(/^a drives this room/);
    expect(cue.textContent).toContain("Session › Driver");
    // Once viewer becomes driver, the inline cue hides and Now (next step) appears.
    c.state.apply({ ...queued(1, "human:a", ""), type: "driver", payload: { from: "human:a", to: "human:b", epoch: 5, reason: "given" } });
    c.controls.refresh();
    expect(shown(c.radio("now"))).toBe(true);
    expect(cue.hidden).toBe(true);
  });
});

describe("the control groups", () => {
  afterEach(() => vi.useRealTimers());

  it("groups the controls under Run, Driver and Room, with Room behind a toggle", () => {
    const { root } = mountOwner();
    expect([...root.querySelectorAll(":scope > section > h2, :scope > details > summary")].map((h) => h.textContent)).toEqual(["Run", "Driver", "Room"]);
    expect(root.querySelector<HTMLDetailsElement>("details.group-room")?.open).toBe(false);
  });

  it("confirms interrupt, take, close and steer-now inline, with a cancel", () => {
    const { root, sent } = mountOwner();
    const close = root.querySelector('button[data-act="close"]') as HTMLButtonElement;
    close.click();
    expect(root.querySelector('button[data-act="close"]')?.textContent).toBe("Confirm: close room");
    (root.querySelector('button[data-act="close-cancel"]') as HTMLButtonElement).click();
    expect(root.querySelector('button[data-act="close"]')?.textContent).toBe("Close room");
    expect(sent).toEqual([]);
    close.click(); (root.querySelector('button[data-act="close"]') as HTMLButtonElement).click();
    expect(sent.at(-1)).toMatchObject({ action: { kind: "close" } });
    expect(root.querySelector('button[data-act="interrupt"]')?.classList.contains("destructive")).toBe(true);
    expect(root.querySelector('button[data-act="close"]')?.classList.contains("destructive")).toBe(true);
    // Pink is for what ends or discards something: taking the token or steering now does neither.
    for (const a of ["driver_take", "promote_queued"]) {
      const b = root.querySelector<HTMLElement>(`[data-act="${a}"]`);
      expect(b?.classList.contains("destructive") ?? false, a).toBe(false);
    }
  });

  it.each([[undefined, ""], ["plain", ""], ["primary", "primary"], ["destructive", "destructive"]] as const)(
    "dresses a confirm of tone %s as \"%s\"", (tone, cls) => {
      expect(confirmButton("go", "go", () => {}, undefined, { tone }).querySelector("button")!.className).toBe(cls);
    });

  it("puts the confirm back after 10 s, and the cancel returns the focus to the button", () => {
    vi.useFakeTimers();
    let done = 0;
    const span = confirmButton("Interrupt", "interrupt", () => done++);
    document.body.append(span);
    const b = span.querySelector<HTMLButtonElement>('button[data-act="interrupt"]')!;
    b.click();
    expect(span.textContent).toBe("Confirm: interruptCancel");
    expect(span.getAttribute("aria-live")).toBe("polite"); // the confirm is announced
    vi.advanceTimersByTime(10_000);
    expect(b.textContent).toBe("Interrupt");
    expect(span.querySelector('[data-act="interrupt-cancel"]')).toBeNull();
    b.click();
    span.querySelector<HTMLButtonElement>('[data-act="interrupt-cancel"]')!.focus();
    span.querySelector<HTMLButtonElement>('[data-act="interrupt-cancel"]')!.click();
    expect(document.activeElement).toBe(b);
    expect(done).toBe(0);
    b.click(); b.click();
    expect(done).toBe(1);
    vi.advanceTimersByTime(10_000); // the timer of a confirmed click is gone: nothing resets twice
    expect(b.textContent).toBe("Interrupt");
    span.remove();
  });

  // A focused cancel that the timeout removes hands the focus to its button, not the page.
  it("keeps the focus on the confirm when the cancel goes at the timeout", () => {
    vi.useFakeTimers();
    const span = confirmButton("Interrupt", "interrupt", () => {});
    document.body.append(span);
    try {
      const b = span.querySelector<HTMLButtonElement>('button[data-act="interrupt"]')!;
      b.click();
      span.querySelector<HTMLButtonElement>('[data-act="interrupt-cancel"]')!.focus();
      vi.advanceTimersByTime(10_000);
      expect(document.activeElement).toBe(b);
    } finally { span.remove(); }
  });

  it("cancels confirmButton on Escape, returns focus to trigger, and resets auto-dismiss timer on focusin/keydown", () => {
    vi.useFakeTimers();
    let done = 0;
    const outerKey = vi.fn();
    const host = document.createElement("div");
    host.addEventListener("keydown", outerKey);
    const span = confirmButton("Interrupt", "interrupt", () => done++);
    host.append(span);
    document.body.append(host);
    try {
      const b = span.querySelector<HTMLButtonElement>('button[data-act="interrupt"]')!;
      b.click();
      const cancel = span.querySelector<HTMLButtonElement>('[data-act="interrupt-cancel"]')!;
      vi.advanceTimersByTime(7_000);
      cancel.focus(); // focusin resets the 10 s timer
      vi.advanceTimersByTime(7_000);
      expect(b.textContent).toBe("Confirm: interrupt"); // still armed at 14 s total
      cancel.dispatchEvent(new KeyboardEvent("keydown", { key: "Tab", bubbles: true, cancelable: true }));
      vi.advanceTimersByTime(7_000);
      expect(b.textContent).toBe("Confirm: interrupt"); // keydown reset the timer again

      // Escape cancels immediately, returns focus to the trigger button, and does not bubble out.
      outerKey.mockClear();
      const esc = new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true });
      cancel.dispatchEvent(esc);
      expect(esc.defaultPrevented).toBe(true);
      expect(outerKey).not.toHaveBeenCalled();
      expect(b.textContent).toBe("Interrupt");
      expect(span.querySelector('[data-act="interrupt-cancel"]')).toBeNull();
      expect(document.activeElement).toBe(b);
      expect(done).toBe(0);
    } finally {
      host.remove();
    }
  });

  it("cancels mountStop on Escape and resets auto-dismiss timer on keyboard interaction", () => {
    vi.useFakeTimers();
    const host = document.createElement("div");
    document.body.append(host);
    try {
      const state = new RoomState("human:a", 4);
      const stop = mountStop(host, { send: () => true }, state, () => you("human:o", "owner"));
      stop.setSummary({ status: { phase: "Implementing", issue: null } } as never);
      const btn = host.querySelector<HTMLButtonElement>('button[data-act="stop_task"]')!;
      btn.click();
      const discard = host.querySelector<HTMLInputElement>('input[name="stopDiscard"]')!;
      vi.advanceTimersByTime(7_000);
      discard.focus();
      vi.advanceTimersByTime(7_000);
      expect(btn.textContent).toBe("Confirm: stop"); // focusin kept it armed

      const esc = new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true });
      discard.dispatchEvent(esc);
      expect(esc.defaultPrevented).toBe(true);
      expect(btn.textContent).toBe("Stop");
      expect(host.querySelector('input[name="stopDiscard"]')).toBeNull();
      expect(document.activeElement).toBe(btn);
    } finally {
      host.remove();
    }
  });

  it("keeps mountStartAnyway flat in the DOM and recovers from a stalled ack", async () => {
    vi.useFakeTimers();
    const host = document.createElement("div");
    const sent: Record<string, any>[] = [];
    const state = new RoomState("human:a", 4);
    const start = mountStartAnyway(host, { send: (f) => { sent.push(f); return true; } }, state, () => you("human:o", "owner"), () => true);
    start.setSummary({ status: { phase: "Triaged", waitsFor: { issue: 12, why: "open" } } } as never);

    // Flat DOM: no .confirm nested inside .confirm.
    expect(host.querySelectorAll(".confirm")).toHaveLength(1);
    expect(host.querySelector(".confirm .confirm")).toBeNull();

    const btn = host.querySelector<HTMLButtonElement>('button[data-act="start_anyway"]')!;
    const ack = host.querySelector<HTMLElement>(".stop-ack")!;
    btn.click();
    btn.click();
    expect(btn.disabled).toBe(true);
    expect(ack.textContent).toBe("Sending…");

    // Accepted ack keeps the button disabled until the task moves, or recovers after stopStallAfter.
    start.onAck({ type: "ack", clientSeq: sent[0].clientSeq, seq: 1 });
    await vi.advanceTimersByTimeAsync(0);
    expect(btn.disabled).toBe(true);
    expect(ack.textContent).toBe("Start requested — a run starts next.");

    await vi.advanceTimersByTimeAsync(stopStallAfter - 1);
    expect(btn.disabled).toBe(true);
    await vi.advanceTimersByTimeAsync(1);
    expect(btn.disabled).toBe(false);
    expect(ack.textContent).toContain("has not moved yet");

    // When the task moves and hides Start anyway before the stall timeout, the timer is cancelled cleanly.
    btn.click();
    btn.click();
    start.onAck({ type: "ack", clientSeq: sent[1].clientSeq, seq: 2 });
    await vi.advanceTimersByTimeAsync(0);
    expect(btn.disabled).toBe(true);
    start.setSummary({ status: { phase: "Queued" } } as never);
    expect(start.offered()).toBe(false);
    await vi.advanceTimersByTimeAsync(stopStallAfter);
    expect(ack.textContent).toBe("");
    expect(btn.disabled).toBe(false);
  });

  // MUST: an armed confirm whose control is hidden disarms, so a re-shown one asks again.
  it("disarms interrupt, take, close and steer now whenever they are hidden", () => {
    const owner = setup(you("human:a", "owner")); // human:a drives
    owner.state.apply({ ...queued(1, "human:a", "go"), type: "message", payload: { kind: "chat", text: "go", delivery: "queued" } });
    owner.state.apply({ ...queued(2, "system:room-broker", ""), type: "participant", payload: { principal: "agent:r1", change: "joined" } });
    owner.controls.refresh();
    const arm = (act: string) => owner.root.querySelector<HTMLButtonElement>(`button[data-act="${act}"]`)!;
    for (const act of ["interrupt", "promote_queued", "close"]) arm(act).click();
    expect(arm("interrupt").textContent).toBe("Confirm: interrupt");
    // The token moves away: interrupt hides, take shows; a watcher role hides the queue.
    owner.state.apply({ ...queued(3, "human:a", ""), type: "driver", payload: { from: "human:a", to: "human:z", epoch: 9, reason: "given" } });
    owner.controls.refresh();
    owner.state.apply({ ...queued(4, "human:z", ""), type: "driver", payload: { from: "human:z", to: "human:a", epoch: 10, reason: "given" } });
    owner.controls.refresh();
    expect(arm("interrupt").textContent).toBe("Interrupt");
    expect(owner.root.querySelector('[data-act="interrupt-cancel"]')).toBeNull();
    // Room's toggle closed hides close.
    const room = owner.root.querySelector<HTMLDetailsElement>("details.group-room")!;
    room.open = true;
    arm("close").click();
    room.open = false;
    room.dispatchEvent(new Event("toggle"));
    expect(arm("close").textContent).toBe("Close room");
    // A seal hides the driver group: take disarms with it.
    const t = setup(you("human:o", "owner"));
    t.field<HTMLInputElement>("takeReason").value = "away";
    t.root.querySelector<HTMLButtonElement>('button[data-act="driver_take"]')!.click();
    t.state.apply({ ...queued(5, "system:room-broker", ""), type: "state_changed", payload: { kind: "room_phase", phase: "Closed" } });
    t.controls.refresh();
    expect(t.root.querySelector('button[data-act="driver_take"]')!.textContent).toBe("Take over");
    // The queue hides for a watcher: its steer now disarms.
    const w = { ...you("human:a", "owner") };
    const q = setup(w);
    q.state.apply({ ...queued(1, "human:a", "go"), type: "message", payload: { kind: "chat", text: "go", delivery: "queued" } });
    q.controls.refresh();
    q.root.querySelector<HTMLButtonElement>('button[data-act="promote_queued"]')!.click();
    w.role = "watcher";
    q.controls.refresh();
    w.role = "owner";
    q.controls.refresh();
    expect(q.root.querySelector('button[data-act="promote_queued"]')!.textContent).toBe("Steer now");
  });

  // WCAG 2.5.3: a field's accessible name holds the label a sighted human reads.
  it("names every labelled field with its visible label first", () => {
    const { wrap } = mountOwner();
    const labels = [...wrap.querySelectorAll("label")];
    expect(labels.length).toBeGreaterThan(5);
    for (const l of labels) {
      const field = l.control!;
      const visible = [...l.childNodes].filter((n) => n !== field).map((n) => n.textContent).join("").trim().toLowerCase();
      const name = field.getAttribute("aria-label")?.toLowerCase() ?? visible;
      expect(name.startsWith(visible), `${visible} → ${name}`).toBe(true);
    }
  });

  // Spec: the delivery notice sits beside the group it is about.
  it("puts the delivery notice right after the Deliver to group, the hint over the field", () => {
    const { dock } = mountOwner();
    const group = dock.querySelector("fieldset.delivery")!;
    expect(group.nextElementSibling?.id).toBe("delivery-notice");
    expect(dock.querySelector(".composer-head > #delivery-hint")).not.toBeNull();
    for (const r of dock.querySelectorAll('input[name="delivery"]')) expect(r.getAttribute("aria-describedby")).toBe("delivery-notice delivery-hint");
  });

  // Spec: a principal shows short, the full id as its title, as in the strip.
  it("shows the driver, the members and the queue's authors short, the full id as a title", () => {
    const c = setup(you("human:a", "owner"), "human:291847362183");
    c.state.apply({ ...queued(1, "human:291847362183", "go"), type: "message", payload: { kind: "chat", text: "go", delivery: "queued" } });
    c.state.apply({ ...queued(2, "system:room-broker", ""), type: "participant", payload: { principal: "human:999999999999", change: "joined", role: "watcher" } });
    c.controls.refresh();
    const holder = c.root.querySelector(".driver-holder")!;
    expect(holder.textContent).toBe("driver: 2918…");
    expect(holder.querySelector("[title]")?.getAttribute("title")).toBe("human:291847362183");
    const member = c.root.querySelector(".members li")!;
    expect(member.textContent).toBe("9999… · watcher");
    expect(member.querySelector("[title]")?.getAttribute("title")).toBe("human:999999999999");
    const item = c.root.querySelector(".queue li")!;
    expect(item.textContent).toMatch(/^#1 2918…: go/);
    expect(item.querySelector("[title]")?.getAttribute("title")).toBe("human:291847362183");
    const mine = setup(you("human:a", "owner"));
    expect(mine.root.querySelector(".driver-holder")!.textContent).toBe("driver: you");
  });

  it("shows the PR URL only for a reviewer and the egress field under advanced", () => {
    const { root } = mountOwner();
    const role = root.querySelector('select[name="role"]') as HTMLSelectElement;
    expect((root.querySelector('input[name="prUrl"]') as HTMLInputElement).hidden).toBe(true);
    role.value = "reviewer"; role.dispatchEvent(new Event("change"));
    expect((root.querySelector('input[name="prUrl"]') as HTMLInputElement).hidden).toBe(false);
    expect(root.querySelector('input[name="egress"]')?.closest("details")?.querySelector("summary")?.textContent).toBe("Advanced");
  });

  it("labels its fields with visible text, not placeholders", () => {
    const { wrap } = mountOwner();
    for (const name of ["role", "prUrl", "giveTo", "takeReason", "invitee", "memberRole", "delivery"]) {
      const f = wrap.querySelector<HTMLElement>(`[name="${name}"]`)!;
      expect(f.closest("label")?.textContent?.trim(), name).toBeTruthy();
      expect(f.getAttribute("placeholder"), name).toBeNull();
    }
    expect(wrap.querySelector('select[name="role"]')!.closest("label")!.firstChild!.textContent).toBe("Start a run as");
    expect(wrap.querySelector("fieldset.delivery > legend")!.textContent).toBe("Deliver to");
  });

  it("hides Run and Driver once the room is sealed", () => {
    const { root, state, controls } = mountOwner();
    state.apply(ev(9, "state_changed", { kind: "room_phase", phase: "Closed", reason: "owner" }));
    controls.refresh();
    expect((root.querySelector(".group-run") as HTMLElement).hidden).toBe(true);
    expect((root.querySelector(".group-driver") as HTMLElement).hidden).toBe(true);
  });

  it("names the driver without its epoch", () => {
    const { root } = mountOwner();
    expect(root.querySelector(".driver-holder")?.textContent).toBe("driver: you");
  });

  it("lists the members as text and hides the Room group from anyone but an owner", () => {
    const hostile = 'human:<img src=x onerror="alert(1)">';
    const o = mountOwner();
    o.state.apply(ev(2, "participant", { principal: hostile, change: "joined", role: "collaborator", approver: true }));
    o.controls.refresh();
    expect(o.root.querySelector("ul.members")?.textContent).toBe("<img… · collaborator · approver");
    expect(o.root.querySelector("ul.members [title]")?.getAttribute("title")).toBe(hostile); // the full id, as text
    expect(o.root.querySelector("img")).toBeNull();
    const c = setup(you("human:c", "collaborator"));
    expect(c.root.querySelector<HTMLElement>(".group-room")!.hidden).toBe(true);
  });

  it("provides one Stop button with a discard checkbox inside its two-press confirm, and removes the factory/stop line from the owner fold", () => {
    // Owner fold no longer carries the factory/stop label instruction or duplicate cancel/discard controls.
    const o = mountOwner();
    o.controls.setSummary({ status: { phase: "Implementing", issue: { number: 74, url: "https://github.com/Smana/x/issues/74" } } } as never);
    expect(o.root.querySelector(".stop")).toBeNull();
    expect(o.root.textContent).not.toContain("label the issue");
    expect(o.root.textContent).not.toContain("factory/stop");
    expect(o.btn("cancel_task")).toBeNull();
    expect(o.btn("discard_task")).toBeNull();

    // Header Stop control: one button behind two-press confirm with discard checkbox inside confirm.
    const sent: Record<string, any>[] = [];
    const state = new RoomState("human:a", 4);
    const host = document.createElement("div");
    let viewer = you("human:o", "owner");
    let stopEnabled = false;
    const stop = mountStop(host, { send: (f) => { sent.push(f); return true; } }, state, () => viewer, () => stopEnabled);
    const stopBtn = () => [...host.querySelectorAll<HTMLButtonElement>('button[data-act="stop_task"]')].find(shown) ?? null;
    expect(stopBtn()).toBeNull(); // no summary yet
    stop.setSummary({ status: { phase: "Done", issue: null } } as never);
    expect(stopBtn()).toBeNull();
    // The factory stops an escalated task too, and only Stop can discard its pull request.
    stop.setSummary({ status: { phase: "Escalated", issue: null } } as never);
    expect(stopBtn()!.textContent).toBe("Stop");
    stop.setSummary({ status: { phase: "Implementing", issue: null } } as never);
    expect(stopBtn()!.textContent).toBe("Stop");
    expect(host.querySelector('input[name="stopDiscard"]')).toBeNull();

    // First click arms confirm and reveals the discard checkbox inside the confirm.
    stopBtn()!.click();
    expect(sent).toHaveLength(0);
    expect(stopBtn()!.textContent).toBe("Confirm: stop");
    const discard = host.querySelector<HTMLInputElement>('input[name="stopDiscard"]')!;
    expect(discard).not.toBeNull();
    expect(discard.checked).toBe(false);
    expect(discard.getAttribute("aria-label")).toBeTruthy();

    // Second click without discard sends cancel.
    stopBtn()!.click();
    expect(sent.map((f) => f.action)).toEqual([{ kind: "cancel" }]);
    expect(stopBtn()!.textContent).toBe("Stop");
    expect(host.querySelector('input[name="stopDiscard"]')).toBeNull();
    // In flight the button waits; a refusal says why, in place, and gives it back.
    expect(stopBtn()!.disabled).toBe(true);
    const stopAck = host.querySelector<HTMLElement>(".stop-ack")!;
    expect(stopAck.getAttribute("role")).toBe("status");
    expect(stopAck.textContent).toBe("Sending stop…");
    stop.onAck({ type: "ack", clientSeq: sent[0].clientSeq, rejected: "not_maintainer" });
    expect(stopAck.textContent).toBe(rejection("not_maintainer"));
    expect(stopBtn()!.disabled).toBe(false);

    // Arming again and checking discard sends discard: true (and uses kind: "stop" when stop roomAct is enabled).
    stopEnabled = true;
    stopBtn()!.click();
    host.querySelector<HTMLInputElement>('input[name="stopDiscard"]')!.checked = true;
    stopBtn()!.click();
    expect(sent.map((f) => f.action)).toEqual([{ kind: "cancel" }, { kind: "stop", discard: true }]);
    stop.onAck({ type: "ack", clientSeq: sent[1].clientSeq });
    expect(stopAck.textContent).toBe("Stop requested — the task is stopping.");

    // A task that asks about a dropped issue takes what waits behind it along: the box says so.
    stop.setSummary({ status: { phase: "Escalated", issue: null, waitsFor: { issue: 12, why: "dropped", behind: 1 } } } as never);
    expect(host.querySelector(".stop-discard")).toBeNull();
    stop.onAck({ type: "ack", clientSeq: sent[1].clientSeq, rejected: "conflict" });
    stopBtn()!.click();
    expect(host.querySelector(".stop-discard")!.textContent).toBe(" Discard PR, branch and issue, and the tasks that wait behind it (1)");
    stop.setSummary({ status: { phase: "Implementing", issue: null } } as never);
    expect(host.querySelector(".stop-discard")!.textContent).toBe(" Discard PR, branch and issue");
    [...host.querySelectorAll("button")].find((b) => b.textContent === "Cancel")!.click();

    // Collaborator sees Stop when stop roomAct is enabled, not when disabled; watcher never sees it.
    viewer = you("human:c", "collaborator");
    stop.refresh();
    expect(stopBtn()).not.toBeNull();
    stopEnabled = false;
    stop.refresh();
    expect(stopBtn()).toBeNull();
    viewer = you("human:w", "watcher");
    stopEnabled = true;
    stop.refresh();
    expect(stopBtn()).toBeNull();

    // Ended phase or sealed room hides Stop.
    viewer = you("human:o", "owner");
    stop.refresh();
    expect(stopBtn()).not.toBeNull();
    stop.setSummary({ status: { phase: "Stopped", issue: null } } as never);
    expect(stopBtn()).toBeNull();
    stop.setSummary({ status: { phase: "Implementing", issue: null } } as never);
    state.sealed = true;
    stop.refresh();
    expect(stopBtn()).toBeNull();

    expect(rejection("not_maintainer")).toContain("owner or a maintainer");
    expect(rejection("act_not_enabled")).not.toContain("does not know");
  });
});

describe("mountComposer", () => {
  it("disables Send while not live, and hides the composer in a sealed room", () => {
    const c = mountOwner();
    const send = c.dock.querySelector<HTMLButtonElement>('button[data-act="message"]')!;
    c.composer.setLive(false);
    expect(send.disabled).toBe(true);
    expect(c.field<HTMLTextAreaElement>("text").hidden).toBe(false); // nothing hides: the draft stays in view
    c.composer.setLive(true);
    expect(send.disabled).toBe(false);
    c.state.apply(ev(9, "state_changed", { kind: "room_phase", phase: "Closed", reason: "owner" }));
    c.controls.refresh();
    expect(c.dock.hidden).toBe(true);
    for (const f of [c.field("text"), c.field("delivery"), send]) expect(shown(f)).toBe(false);
  });

  it("sends on Ctrl+Enter or Cmd+Enter, and takes Enter alone as a new line", () => {
    const c = mountOwner();
    const text = c.field<HTMLTextAreaElement>("text");
    text.value = "first line";
    const press = (init: KeyboardEventInit) => {
      const e = new KeyboardEvent("keydown", { key: "Enter", cancelable: true, ...init });
      text.dispatchEvent(e);
      return e;
    };
    expect(press({}).defaultPrevented).toBe(false);
    expect(c.sent).toHaveLength(0);
    expect(press({ ctrlKey: true }).defaultPrevented).toBe(true);
    expect(c.acts()).toEqual([{ kind: "message", text: "first line", delivery: "queued" }]);
    c.composer.onAck({ type: "ack", clientSeq: c.sent[0].clientSeq, rejected: "rate_limited" }); // one at a time: answered first
    press({ metaKey: true });
    expect(c.sent).toHaveLength(2);
  });

  it("labels Send in words beside its icon, and switches its accessible label between idle and running", () => {
    const c = mountOwner();
    const send = c.btn("message")!;
    const text = c.field<HTMLTextAreaElement>("text");
    expect(send.textContent).toBe("Send");
    expect(send.querySelector("svg")?.getAttribute("aria-hidden")).toBe("true");
    // Idle: visible label and aria-label read "Add instruction for next run".
    expect(text.getAttribute("aria-label")).toBe("Add instruction for next run");
    expect(text.labels?.[0].textContent).toBe("Add instruction for next run");
    // Running: switches to "Guide the agent".
    c.state.apply({ ...queued(0, "system:room-broker", ""), type: "participant", payload: { principal: "agent:r1", change: "joined" } });
    c.controls.refresh();
    expect(text.getAttribute("aria-label")).toBe("Guide the agent");
    expect(text.labels?.[0].textContent).toBe("Guide the agent");
  });

  it("unifies Now (next step) and Next run behind one Send button under system:factory with four-eyes notice", () => {
    const c = setup(you("human:col", "collaborator"), "system:factory", 4);
    const fourEyes = () => c.dock.querySelector<HTMLElement>(".four-eyes-notice")!;
    // No second Steer now button anywhere in the composer.
    expect(c.dock.querySelector('button[data-act="steer_now"]')).toBeNull();
    // Idle: only Next run is active; four-eyes notice stays hidden.
    expect(shown(c.radio("now"))).toBe(false);
    expect(shown(c.radio("queued"))).toBe(false);
    expect(c.delivery()).toBe("queued");
    expect(fourEyes().hidden).toBe(true);

    // Live run joins while system:factory drives: Now (next step) is default, one primary Send button, four-eyes notice shown.
    c.state.apply({ ...queued(1, "system:room-broker", ""), type: "participant", payload: { principal: "agent:r1", change: "joined" } });
    c.controls.refresh();
    expect(c.dock.querySelectorAll("button.send")).toHaveLength(1);
    expect(c.dock.querySelector('button[data-act="steer_now"]')).toBeNull();
    expect(shown(c.radio("now"))).toBe(true);
    expect(shown(c.radio("queued"))).toBe(true);
    expect(c.delivery()).toBe("now");
    expect(fourEyes().hidden).toBe(false);
    expect(fourEyes().textContent).toBe("You will not be able to approve this run's push.");

    // Clicking Send in Now (next step) mode sends {kind: "steer_now", text}, clears text and announces outcome on ack.
    const text = c.field<HTMLTextAreaElement>("text");
    const send = c.btn("message")!;
    text.value = "wrong file";
    send.click();
    expect(c.acts()).toEqual([{ kind: "steer_now", text: "wrong file" }]);
    expect(text.value).toBe("wrong file");
    c.controls.onAck({ type: "ack", clientSeq: c.sent[0].clientSeq, seq: 9, result: { result: "delivered", runId: "r1", ref: 8 } });
    expect(text.value).toBe("");
    const receipt = () => c.dock.querySelector<HTMLElement>(".steer-receipt")!.textContent;
    expect(receipt()).toBe("Your steer is on its way: the agent reads it at its next step.");

    // Queued due to steer cap reports why.
    text.value = "one more";
    send.click();
    c.controls.onAck({ type: "ack", clientSeq: c.sent[1].clientSeq, seq: 10, result: { result: "queued", reason: "steer_cap", ref: 10 } });
    expect(receipt()).toContain("Steer limit reached");

    // Switching to Next run sends {kind: "message", delivery: "queued"} and hides four-eyes notice.
    c.pick("queued");
    expect(fourEyes().hidden).toBe(true);
    text.value = "for next run";
    send.click();
    expect(c.acts().at(-1)).toEqual({ kind: "message", text: "for next run", delivery: "queued" });
    c.controls.onAck({ type: "ack", clientSeq: c.sent[2].clientSeq, seq: 11 });

    // Socket offline disables Send.
    c.composer.setLive(false);
    expect(send.disabled).toBe(true);
    c.composer.setLive(true);
    expect(send.disabled).toBe(false);

    // When another human takes the token, Now (next step) is replaced by an inline cue naming them and Send sends steer_now.
    c.state.apply({ ...queued(2, "human:a", ""), type: "driver", payload: { from: "system:factory", to: "human:a", epoch: 5, reason: "requested" } });
    c.controls.refresh();
    expect(shown(c.radio("now"))).toBe(false);
    expect(fourEyes().hidden).toBe(true);
    expect(c.dock.querySelector<HTMLElement>(".steer-cue")!.hidden).toBe(false);
    expect(c.dock.querySelector<HTMLElement>(".steer-cue")!.textContent).toMatch(/^a drives this room/);
    text.value = "for driver";
    send.click();
    expect(c.acts().at(-1)).toEqual({ kind: "steer_now", text: "for driver" });

    // When the viewer themselves holds the token and a run is live, Now (next step) sends steering and shows four-eyes notice.
    const d = setup(you("human:a", "owner"), "human:a", 4);
    d.state.apply({ ...queued(1, "system:room-broker", ""), type: "participant", payload: { principal: "agent:r1", change: "joined" } });
    d.controls.refresh();
    const dFourEyes = d.dock.querySelector<HTMLElement>(".four-eyes-notice")!;
    expect(d.delivery()).toBe("now");
    expect(dFourEyes.hidden).toBe(false);
    d.field<HTMLTextAreaElement>("text").value = "direct steer";
    d.btn("message")!.click();
    expect(d.acts()).toEqual([{ kind: "message", text: "direct steer", delivery: "steering" }]);
    d.pick("queued");
    expect(dFourEyes.hidden).toBe(true);
  });

  it("prefillGuide populates and focuses the textarea without auto-sending", () => {
    const dock = document.createElement("footer");
    document.body.append(dock);
    try {
      const sent: Record<string, unknown>[] = [];
      const state = new RoomState("system:factory", 4);
      const guide = mountGuideComposer(dock, { send: (f) => { sent.push(f); return true; } }, state, you("human:c", "collaborator"));
      guide.refresh();
      const text = dock.querySelector<HTMLTextAreaElement>('textarea[name="text"]')!;
      guide.prefillGuide("Bump timeout to 30s");
      expect(text.value).toBe("Bump timeout to 30s");
      expect(document.activeElement).toBe(text);
      expect(sent).toHaveLength(0);
    } finally {
      dock.remove();
    }
  });
});

describe("refresh", () => {
  // R10: every event refreshes the controls. The field the human is in keeps its
  // focus: refresh used to re-mount every section, and the driver's fields with it.
  it("keeps the focused field across refreshes", () => {
    const approvals = [{ approvalId: "ap1", runId: "7f3cq2xz", callId: "c3", class: "forge.pr", action: {},
      expiresAt: "2026-10-01T10:30:00Z", seq: 3 }];
    // The approval's reason field moved to the needs-you panel (needs.test.ts).
    for (const [who, name] of [["human:a", "text"], ["human:a", "giveTo"], ["human:o", "takeReason"]]) {
      const c = setup(you(who, "owner"));
      c.state.reset({ driver: "human:a", driverEpoch: 4, approvals }, 10);
      c.controls.refresh();
      document.body.append(c.wrap);
      const f = c.field<HTMLInputElement>(name);
      f.focus();
      expect(document.activeElement, name).toBe(f);
      c.controls.refresh();
      c.state.apply(queued(11, "human:c", "an event between")); // re-renders the queue
      c.controls.refresh();
      expect(document.activeElement, name).toBe(f);
      c.wrap.remove();
    }
  });
});

describe("accessible names", () => {
  // R10: a placeholder is not a name; every field says what it is for.
  it("names every form control", () => {
    const approvals = [{ approvalId: "ap1", runId: "7f3cq2xz", callId: "c3", class: "forge.pr", action: {},
      expiresAt: "2026-10-01T10:30:00Z", seq: 3 }];
    const roots: HTMLElement[] = [newRoomForm()];
    for (const who of ["human:a", "human:o"]) { // the driver's fields, then an owner's who does not drive
      const c = setup(you(who, "owner"));
      c.state.reset({ driver: "human:a", driverEpoch: 4, approvals }, 10);
      c.controls.refresh();
      roots.push(c.wrap);
    }
    const fields = roots.flatMap((r) => [...r.querySelectorAll<HTMLElement>("input, select, textarea")]);
    expect(fields.length).toBeGreaterThanOrEqual(10);
    for (const f of fields) expect(f.getAttribute("aria-label")?.trim() || f.closest("label")?.querySelector("span")?.textContent, f.getAttribute("name") ?? f.tagName).toBeTruthy();
  });
});

// The approval cards moved to the needs-you panel (needs.test.ts); the controls keep none.
describe("approvals", () => {
  const pending = { approvalId: "ap1", runId: "7f3cq2xz", callId: "call_3", class: "forge.pr", action: {},
    expiresAt: "2026-10-01T10:30:00Z", seq: 3 };

  it("leave the controls: no card, no decide button", () => {
    const c = setup(you("human:own", "owner"));
    c.state.reset({ driver: "human:a", driverEpoch: 4, approvals: [pending] }, 10);
    c.controls.refresh();
    expect(c.root.querySelector(".approval")).toBeNull();
    expect(c.btn("approve")).toBeNull();
  });

  // Review 5.3 I2: policy Decide is the approver flag, whatever the room role; a watcher
  // who approves decides in the panel and gets nothing in the controls.
  it("give a watcher who approves nothing else", () => {
    const c = setup({ ...you("human:wat", "watcher"), approver: true });
    c.state.reset({ driver: "human:a", driverEpoch: 4, approvals: [pending] }, 10);
    c.controls.refresh();
    expect([...c.root.children].filter(shown).map((e) => e.className)).toEqual([]);
    expect(shown(c.field("text"))).toBe(false);
    expect(c.btn("driver_request")).toBeNull();
    expect(hasControls({ ...you("human:wat", "watcher"), approver: true })).toBe(true);
    expect(hasControls(you("human:wat", "watcher"))).toBe(false); // a plain watcher gets nothing
    expect(hasControls(you("human:col", "collaborator"))).toBe(true);
    // Promoted to collaborator by an invite: the state frame updates you in place.
    const who = { ...you("human:wat", "watcher"), approver: true };
    const p = setup(who);
    who.role = "collaborator";
    p.controls.refresh();
    expect(shown(p.field("text"))).toBe(true);
  });

  it("explains a refused decision", () => {
    expect(rejection("already_decided")).toBe("Another approver decided first.");
    expect(rejection("four_eyes")).toBe("This room needs an approver who did not prompt the turn.");
  });
});

describe("rejection", () => {
  // Every reason website/content/docs/reference/api.md lists for an ack gets its own copy, not the fallback.
  it("has human copy for every rejection the actor can return", () => {
    const api = readFileSync(join(__dirname, "../../website/content/docs/reference/api.md"), "utf8");
    const head = api.indexOf("| `rejected` | Meaning |");
    const table = api.slice(api.indexOf("\n", head) + 1);
    const reasons = [...table.slice(0, table.indexOf("\n\n")).matchAll(/^\| `([a-z_]+)` \|/gm)].map((m) => m[1]);
    expect(reasons.length).toBeGreaterThanOrEqual(15);
    for (const r of reasons) expect(rejection(r), r).not.toContain("does not know");
    expect(rejection("something_new")).toBe("Something this page does not know (something_new)");
  });

  // The broker answers bad_action to a message over 16 KiB of UTF-8, or empty: not a give's copy.
  it("explains a refused message by what a message can get wrong", () => {
    expect(rejection("bad_action", "message")).toBe("The broker refused the message: it is empty, or over 16 KiB once encoded as UTF-8. Shorten it, then send it again.");
    expect(rejection("bad_action", "driver_give")).toMatch(/a give goes to a member who can drive/);
    expect(rejection("bad_action")).not.toMatch(/give/);
    expect(rejection("stale_epoch", "message")).toBe(rejection("stale_epoch"));
  });
});

describe("the UI's sources", () => {
  // T10: room text reaches the page as text nodes only, and no URL or handler
  // attribute is set from a string (review 4.5 M5).
  const sinks = /innerHTML|outerHTML|insertAdjacentHTML|document\.write|srcdoc|DOMParser|createContextualFragment|setAttribute\(\s*["'](?:href|src|on)/;
  it("never build HTML from a string", () => {
    const dir = join(__dirname, "../src");
    for (const f of readdirSync(dir).filter((n) => n.endsWith(".ts"))) {
      expect(readFileSync(join(dir, f), "utf8"), f).not.toMatch(sinks);
    }
  });
  it("catch each sink the scan names", () => {
    for (const s of ["e.innerHTML = x", "f.srcdoc = x", "new DOMParser()", "r.createContextualFragment(x)",
      "a.setAttribute('href', x)", 'i.setAttribute( "src", x)', 'b.setAttribute("onclick", x)']) expect(s).toMatch(sinks);
    expect('a.setAttribute("title", x)').not.toMatch(sinks);
  });
});
