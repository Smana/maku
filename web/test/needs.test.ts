import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { nav, type NeedItem, type NeedsPage } from "../src/api";
import type { Snapshot } from "../src/conn";
import { RULES } from "../src/approval-help";
import { approvalCard, rejection } from "../src/controls";
import { ackText, mountNeeds, needCard, notSentText, settledFor, stallAfter, stalledText, taskLeft, unansweredText, type NeedHands } from "../src/needs";
import { NEED_FIXTURES } from "../preview/needs-fixtures";
import { RoomState } from "../src/room-state";
import type { Summary } from "../src/summary";

const you = { principal: "human:a", role: "owner", approver: true, driver: true, webUI: true };
const approval = { approvalId: "01M4A", runId: "ikely2yk", callId: "c9", class: "forge.other",
  action: { kind: "TerminalAction", command: "git push origin agent/ibbay5ud", timeout: 600 }, expiresAt: "2099-10-15T15:18:52Z", seq: 13 };
const sum = (needs: Summary["needsYou"]): Summary => ({ apiVersion: "summary/v1", room: "r", url: "u",
  status: { phase: "Implementing", run: null, budget: null, pr: null, issue: null, lastVerdict: null }, needsYou: needs, actions: [],
  notes: { untrusted: true, items: [] }, cursor: "seq:1" });
function mount(state = new RoomState(), sent: Record<string, unknown>[] = [], opts: { needs?: () => Promise<NeedsPage>; hands?: NeedHands } = {}) {
  const root = document.createElement("section");
  const row = document.createElement("details"); row.dataset.callId = "c9"; row.dataset.seq = "12";
  const needs = mountNeeds(root, { send: (f) => { sent.push(f); return true; } }, state, () => you, { rowFor: (id) => (id === "c9" ? row : undefined) }, () => undefined, opts);
  return { root, needs, sent, row };
}

describe("the needs-you panel", () => {
  it("leads an approval card with its command, keeps the JSON behind a toggle, links the call", () => {
    const state = new RoomState(); state.reset({ driver: "human:a", driverEpoch: 1, approvals: [approval] }, 20);
    const { root, needs } = mount(state); needs.refresh();
    const card = root.querySelector("#approval-01M4A")!;
    expect(card.querySelector(".approval-command")?.textContent).toBe("git push origin agent/ibbay5ud");
    expect(card.querySelector("details.approval-json pre")?.textContent).toContain('"timeout": 600');
    expect(card.querySelector("a.approval-call")?.textContent).toBe("see the call #12");
    expect(root.querySelector("h2")?.textContent).toBe("Needs you");
    expect(card.querySelector('button[data-act="approve"]')?.classList.contains("primary")).toBe(true);
    expect(card.querySelector('button[data-act="approve"]')?.textContent).toBe("Approve");
    expect(card.querySelector('button[data-act="deny"]')?.textContent).toBe("Deny");
    expect(card.querySelector('input[name="decisionReason"]')?.getAttribute("aria-label")).toBe("reason for the decision (optional)");
    expect(card.querySelector<HTMLInputElement>('input[name="decisionReason"]')?.autocomplete).toBe("off");
    expect(needs.count()).toBe(1);
  });
  it("sends a decide act and drops the card when the log decides it (review focus 3)", () => {
    const state = new RoomState(); state.reset({ driver: "human:a", driverEpoch: 1, approvals: [approval] }, 20);
    const { root, needs, sent } = mount(state); needs.refresh();
    (root.querySelector('button[data-act="approve"]') as HTMLButtonElement).click();
    expect(sent.at(-1)).toMatchObject({ type: "act", action: { kind: "decide", approvalId: "01M4A", decision: "approved" } });
    state.apply({ v: 1, id: "x", seq: 21, roomId: "r", actor: { kind: "system", id: "system:policy" }, type: "approval_decided", origin: "broker",
      ts: "2026-10-15T15:00:00Z", redactions: [], payload: { approvalId: "01M4A", decision: "approved" } });
    needs.refresh();
    expect(root.querySelector("#approval-01M4A")).toBeNull();
    expect(needs.count()).toBe(0);
  });
  it("says Approving… and takes no second press until the broker answers, then says what it answered", async () => {
    const state = new RoomState(); state.reset({ driver: "human:a", driverEpoch: 1, approvals: [approval] }, 20);
    const { root, needs, sent } = mount(state); needs.refresh();
    const btn = (act: string) => root.querySelector<HTMLButtonElement>(`button[data-act="${act}"]`)!;
    btn("approve").click();
    expect([btn("approve").textContent, btn("approve").getAttribute("aria-busy"), btn("approve").disabled, btn("deny").disabled])
      .toEqual(["Approving…", "true", true, true]);
    btn("approve").click();
    expect(sent).toHaveLength(1);
    needs.onAck({ type: "ack", clientSeq: sent[0].clientSeq as number, rejected: "four_eyes" });
    await vi.waitFor(() => expect(btn("approve").textContent).toBe("Approve"));
    expect(root.querySelector(".approval-status")!.textContent).toBe(rejection("four_eyes", "decide"));
    btn("deny").click();
    expect(btn("deny").textContent).toBe("Denying…");
    needs.onAck({ type: "ack", clientSeq: sent[1].clientSeq as number, seq: 22 });
    await vi.waitFor(() => expect(root.querySelector(".approval-status")!.textContent).toBe("✓ Denied by you."));
    expect(btn("approve")).toBeNull();
  });
  it("names the act a need's card is sending on the button that was pressed", () => {
    const { root, needs, sent } = mount(new RoomState());
    needs.setSummary(sum([{ kind: "recovery", id: "stuck", what: "retry the task", url: "u" }]));
    const retry = () => root.querySelector<HTMLButtonElement>('[data-act="need-retry"]')!;
    expect(retry().className).toBe("primary"); // the card's act, and no loss: never pink
    retry().click();
    retry().click();
    expect([retry().textContent, retry().getAttribute("aria-busy")]).toEqual(["Sending…", "true"]);
    needs.onAck({ type: "ack", clientSeq: sent[0].clientSeq as number, rejected: "conflict" });
    expect([retry().textContent, retry().getAttribute("aria-busy")]).toEqual(["Retry", null]);
  });
  it("lists a merge and a hold from the summary, and is empty when nothing needs you", () => {
    const { root, needs } = mount();
    needs.setSummary(sum([{ kind: "merge", id: "77", what: "a maintainer with admin merges PR #77", url: "https://github.com/o/r/pull/77" },
      { kind: "hold", id: "waiting_human_driver", what: "hand the driver back", url: "u" }]));
    expect([...root.querySelectorAll("li.need .need-title")].map((l) => l.textContent)).toEqual(["Merge the pull request?", "Let the task go on?"]);
    expect(root.querySelector("li.need a.need-go")?.textContent).toBe("Open the pull request ↗");
    expect(needs.count()).toBe(2);
    needs.setSummary(sum([])); needs.refresh();
    expect(root.hidden).toBe(true);
  });
  // U-2: the answer a bounced task waits for is listed, linked to the issue, and counted in the pill.
  it("lists an answer need from the summary and counts it", () => {
    const { root, needs } = mount();
    needs.setSummary(sum([{ kind: "question", id: "3", what: "@alice answers the scoper's question by editing issue #3",
      url: "https://github.com/o/r/issues/3", author: "alice" }]));
    expect(root.querySelector("li.need .need-what")?.textContent).toBe("@alice answers the scoper's question by editing issue #3");
    expect(root.querySelector("li.need a.need-go")?.getAttribute("href")).toBe("https://github.com/o/r/issues/3");
    expect(needs.count()).toBe(1);
    expect(root.hidden).toBe(false);
  });
  it("renders read-only for a watcher who may not decide", () => {
    const state = new RoomState(); state.reset({ driver: "human:a", driverEpoch: 1, approvals: [approval] }, 20);
    const root = document.createElement("section");
    const needs = mountNeeds(root, { send: () => true }, state, () => ({ ...you, role: "watcher", approver: false }), { rowFor: () => undefined });
    needs.refresh();
    expect(root.querySelector("button")).toBeNull();
    expect(root.querySelector(".approval-command")?.textContent).toBe("git push origin agent/ibbay5ud");
    // The pill counts what the viewer may decide: a read-only card is shown, not counted.
    expect(needs.count()).toBe(0);
    expect(root.hidden).toBe(false);
    expect(root.querySelector("h2")?.textContent).toBe("Waiting for an approver");
  });

  // Fix round 1: no empty heading before the first refresh, nor in a room that never connects.
  it("starts hidden, before any refresh", () => {
    expect(mount().root.hidden).toBe(true);
  });

  // A hold or a merge needs this viewer even when it may not decide the approvals.
  it("heads the panel Needs you for a merge or a hold, whoever decides the approvals", () => {
    const state = new RoomState(); state.reset({ driver: "human:a", driverEpoch: 1, approvals: [approval] }, 20);
    const root = document.createElement("section");
    const needs = mountNeeds(root, { send: () => true }, state, () => ({ ...you, role: "collaborator", approver: false }), { rowFor: () => undefined });
    needs.setSummary(sum([{ kind: "hold", id: "waiting_human_driver", what: "hand the driver back", url: "u" }]));
    expect(root.querySelector("h2")?.textContent).toBe("Needs you");
  });

  // The strip's pill and the panel agree: approver OR owner may decide.
  it("counts an approval for an approver and for an owner, never for a sealed room", () => {
    const cases: [string, Snapshot["you"], boolean, number][] = [
      ["an approver collaborator", { ...you, role: "collaborator", approver: true }, false, 1],
      ["an owner who is no approver", { ...you, role: "owner", approver: false }, false, 1],
      ["a collaborator who is neither", { ...you, role: "collaborator", approver: false }, false, 0],
      ["an owner in a sealed room", you, true, 0],
    ];
    for (const [name, who, sealed, want] of cases) {
      const state = new RoomState(); state.reset({ driver: "human:a", driverEpoch: 1, approvals: [approval], sealed }, 20);
      const needs = mountNeeds(document.createElement("section"), { send: () => true }, state, () => who, { rowFor: () => undefined });
      needs.refresh();
      expect(needs.count(), name).toBe(want);
    }
  });

  it("takes the call link to its row, opened, and hides the link while the row is gone", () => {
    const state = new RoomState(); state.reset({ driver: "human:a", driverEpoch: 1, approvals: [approval] }, 20);
    const { root, needs, row } = mount(state); needs.refresh();
    const scrolled = vi.fn();
    row.scrollIntoView = scrolled;
    const link = root.querySelector<HTMLAnchorElement>("a.approval-call")!;
    expect(link.getAttribute("href")).toBe("#");
    link.click();
    expect(scrolled).toHaveBeenCalled();
    expect(row.open).toBe(true);
    const gone = new RoomState(); gone.reset({ driver: "human:a", driverEpoch: 1, approvals: [{ ...approval, callId: "c-old" }] }, 20);
    const g = mount(gone); g.needs.refresh();
    expect(g.root.querySelector<HTMLAnchorElement>("a.approval-call")!.hidden).toBe(true);
  });

  it("names every control, and ties the decide buttons to the command they decide", () => {
    const state = new RoomState(); state.reset({ driver: "human:a", driverEpoch: 1, approvals: [approval] }, 20);
    const { root, needs } = mount(state); needs.refresh();
    for (const f of root.querySelectorAll("input")) expect(f.getAttribute("aria-label")?.trim()).toBeTruthy();
    for (const b of root.querySelectorAll("button")) {
      expect(b.textContent?.trim()).toBeTruthy();
      expect(root.querySelector(`#${b.getAttribute("aria-describedby")}`)).toBe(root.querySelector(".approval-command"));
    }
    expect(root.querySelector('button[data-act="deny"]')?.className).toBe(""); // a refusal destroys nothing: no pink
  });
});

// The list under the cards is the needs route's (CD21), not the summary frame's: the panel reads
// /api/needs?room=<id>, so the page lists what the CLI and the tools list, in the route's order.
describe("the panel's list from the needs route", () => {
  // CD21: the panel's non-approval items are the route's, whatever the summary frame says.
  it("renders the needs route's items", async () => {
    const page: NeedsPage = { apiVersion: "needs/v1", cursor: "2026-11-04T19:10:00Z", items: [
      { kind: "plan_confirmation", id: "2238", room: "26zfnuxm", what: "the scoper proposes a split",
        action: { kind: "comment", label: "comment /factory split on issue #2238", url: "https://github.com/Smana/ai-native-ref/issues/2238" }, source: { kind: "facts" } }] };
    const { root, needs: panel } = mount(new RoomState(), [], { needs: async () => page });
    // The summary's items hold the panel until the read answers, never an empty panel.
    panel.setSummary(sum([{ kind: "merge", id: "77", what: "a maintainer merges PR #77", url: "https://github.com/o/r/pull/77" }]));
    expect(root.textContent).toContain("a maintainer merges PR #77");
    await panel.refresh();
    expect(root.textContent).toContain("Comment /factory split on issue #2238 ↗");
    expect(root.textContent).not.toContain("a maintainer merges PR #77");
    expect(root.querySelector("ul.needs-other li.need a")?.getAttribute("href")).toBe("https://github.com/Smana/ai-native-ref/issues/2238");
    expect(panel.count()).toBe(1);
  });

  // Deciding is the cards': the route lists approvals too, and a second decision path on the same
  // item would be a button that does not know four-eyes or the policy.
  it("leaves an approval to its card, and links only https", async () => {
    const page: NeedsPage = { apiVersion: "needs/v1", items: [
      { kind: "approval", id: "01M4A", room: "r", what: "the agent wants to push", url: "https://broker/r/1#01M4A",
        action: { kind: "decide", label: "decide in the room", url: "https://broker/r/1#01M4A" } },
      { kind: "merge", id: "77", room: "r", what: "a maintainer merges PR #77", url: "javascript:alert(1)",
        action: { kind: "merge", label: "open the pull request", url: "javascript:alert(1)" } }] };
    const { root, needs: panel } = mount(new RoomState(), [], { needs: async () => page });
    await panel.refresh();
    const items = [...root.querySelectorAll("ul.needs-other li")];
    expect(items).toHaveLength(1);
    expect(items[0].textContent).not.toContain("decide in the room");
    expect(items[0].textContent).toContain("a maintainer merges PR #77");
    expect(items[0].querySelector("a")).toBeNull(); // safeLink: not https, text
    expect(items[0].textContent).toContain("javascript:alert(1)");
    expect((items[0] as HTMLElement).dataset.kind).toBe("merge");
  });

  // A read that failed says so in one line and leaves the list it could not refresh in place: a
  // quiet panel is the one thing it must not look like.
  it("keeps the summary's items and says why when the read fails", async () => {
    const { root, needs: panel } = mount(new RoomState(), [], { needs: async () => { throw new Error("The needs list is unavailable: 503."); } });
    panel.setSummary(sum([{ kind: "hold", id: "waiting_human_driver", what: "hand the driver back", url: "u" }]));
    await panel.refresh();
    expect([...root.querySelectorAll("ul.needs-other li")].map((l) => l.className)).toEqual(["need", "needs-stale"]);
    expect(root.querySelector("li.needs-stale .notice")?.textContent).toBe("The needs list is unavailable: 503.");
    const kept = root.querySelector('li.needs-stale [data-act="retry"]');
    expect(kept).not.toBeNull();
    await panel.refresh();
    expect(root.querySelector('li.needs-stale [data-act="retry"]')).toBe(kept); // the same line, so the focus on it stays
    expect(root.hidden).toBe(false);
    expect(panel.count()).toBe(1); // the line is not a need
  });

  // Review Focus 1: a room whose state could not be read contributes nothing, and the panel says so.
  it("says a room's state could not be read, in one line", async () => {
    const page: NeedsPage = { apiVersion: "needs/v1", items: [], unread: ["3kq7x2ma"] };
    const { root, needs: panel } = mount(new RoomState(), [], { needs: async () => page });
    await panel.refresh();
    const line = root.querySelector<HTMLElement>("ul.needs-other li.needs-unread");
    expect(line?.textContent).toContain("3kq7x2ma");
    expect(line?.textContent).toContain("could not be read");
    expect(root.hidden).toBe(false);
    expect(panel.count()).toBe(0);
  });

  // refresh runs on every frame a replay delivers; one read is a scan of every room the caller may
  // read, so a burst of frames costs one.
  it("reads the route on a cadence, not on every frame", async () => {
    vi.useFakeTimers();
    try {
      let reads = 0;
      const { needs: panel } = mount(new RoomState(), [], { needs: async () => { reads++; return { apiVersion: "needs/v1", items: [] }; } });
      vi.setSystemTime(new Date(2026, 10, 5, 10, 0, 0));
      await panel.refresh();
      await panel.refresh();
      await panel.refresh();
      expect(reads).toBe(1);
      vi.setSystemTime(new Date(2026, 10, 5, 10, 0, 6));
      await panel.refresh();
      expect(reads).toBe(2);
    } finally {
      vi.useRealTimers();
    }
  });

  it("bypasses the route cadence when refresh(true) is called, including while a read is in flight", async () => {
    vi.useFakeTimers();
    try {
      let reads = 0;
      let releaseFirst: (() => void) | undefined;
      const { needs: panel } = mount(new RoomState(), [], {
        needs: async () => {
          const n = ++reads;
          if (n === 1) await new Promise<void>((r) => { releaseFirst = r; });
          return { apiVersion: "needs/v1", items: [] };
        },
      });
      vi.setSystemTime(new Date(2026, 10, 5, 10, 0, 0));
      const first = panel.refresh();
      const forcedWhileInFlight = panel.refresh(true);
      expect(reads).toBe(1);
      releaseFirst!();
      await first;
      await forcedWhileInFlight;
      expect(reads).toBe(2);

      // Even immediately after (within routeEvery), refresh(true) reads again while refresh() stays throttled.
      await panel.refresh();
      expect(reads).toBe(2);
      await panel.refresh(true);
      expect(reads).toBe(3);
    } finally {
      vi.useRealTimers();
    }
  });

  it("renders a Team-specific card for mention needs with and without hands.openTeam", async () => {
    let opened = 0;
    const mentionItem = {
      kind: "mention", id: "seq:9", what: "@bob mentioned you in Team",
      url: "https://maku.example/r/3kq7x2ma#team",
      action: { kind: "mention", label: "open the Team tab", url: "https://maku.example/r/3kq7x2ma#team" },
    };
    const withHand = mount(new RoomState(), [], {
      needs: async () => ({ apiVersion: "needs/v1", items: [mentionItem] }),
      hands: { openTeam: () => { opened++; } },
    });
    await withHand.needs.refresh();
    const btn = withHand.root.querySelector<HTMLButtonElement>('button[data-act="need-team"]')!;
    expect(btn.textContent).toBe("Open Team");
    btn.click();
    expect(opened).toBe(1);

    // Without hands.openTeam (standalone / preview), never fall back to "This happens on GitHub."
    const withoutHand = mount(new RoomState(), [], {
      needs: async () => ({ apiVersion: "needs/v1", items: [mentionItem] }),
    });
    await withoutHand.needs.refresh();
    expect(withoutHand.root.querySelector(".need-where")?.textContent).toBe("Open the Team tab to read the mention.");
    expect(withoutHand.root.textContent).not.toContain("GitHub");
  });

  // Fix round 1: a read that failed is itself something to show. With no summary items, no earlier
  // items and no approvals, the panel still lists the warning — never an empty panel — and its heading
  // stays the count's, so the reader is not told "Needs you" over one error line.
  it("shows the warning, and no Needs you heading, when only the read failed", async () => {
    const { root, needs: panel } = mount(new RoomState(), [], { needs: async () => { throw new Error("The needs list is unavailable: 503."); } });
    await panel.refresh();
    expect([...root.querySelectorAll("ul.needs-other li .notice")].map((l) => l.textContent))
      .toEqual(["The needs list is unavailable: 503."]);
    expect(root.querySelector("ul.needs-other li.needs-stale")).not.toBeNull();
    expect(root.hidden).toBe(false);
    expect(root.querySelector("h2")?.textContent).toBe("Waiting for an approver");
    expect(panel.count()).toBe(0); // a warning is not a need
  });
});

// Moved from controls.test.ts: the cards left the controls for the panel.
describe("approval cards", () => {
  const owner = (principal: string, role: string): Snapshot["you"] => ({ principal, role, approver: false, driver: false, webUI: true });
  const pending = (id: string, seq: number, action: unknown = { command: "gh pr create" }) => ({ approvalId: id, runId: "7f3cq2xz",
    callId: "call_" + seq, class: "forge.pr", action, expiresAt: "2099-10-01T10:30:00Z", seq });
  const withApprovals = (who: Snapshot["you"], ...approvals: ReturnType<typeof pending>[]) => {
    const sent: Record<string, any>[] = [];
    const state = new RoomState("human:a", 4);
    state.reset({ driver: "human:a", driverEpoch: 4, approvals }, 10);
    const root = document.createElement("section");
    const needs = mountNeeds(root, { send: (f) => { sent.push(f); return true; } }, state, () => who, { rowFor: () => undefined });
    needs.refresh();
    const btn = (act: string) => root.querySelector<HTMLButtonElement>(`button[data-act="${act}"]`);
    return { root, state, needs, btn, acts: () => sent.map((f) => f.action) };
  };

  it("shows the raw action as text, never markup (T3)", () => {
    const hostile = { command: '<img src=x onerror="alert(1)">', body: "**not** markdown" };
    const c = withApprovals({ ...owner("human:apr", "collaborator"), approver: true }, pending("ap1", 3, hostile));
    const card = c.root.querySelector("ul.approvals li")!;
    expect(c.root.querySelector("img")).toBeNull();
    expect(card.querySelector("strong")).toBeNull();
    expect(card.querySelector(".approval-command")!.textContent).toBe('<img src=x onerror="alert(1)">');
    expect(card.querySelector(".approval-json pre")!.textContent).toBe(JSON.stringify(hostile, null, 2));
    expect(card.querySelector(".approval-meta")!.textContent).toMatch(/^forge\.pr · run 7f3cq2xz · expires /);
  });

  it("leads with the class when the action has no command", () => {
    const c = withApprovals(owner("human:own", "owner"), pending("ap1", 3, { kind: "FileEditorAction", path: "a.go" }));
    expect(c.root.querySelector(".approval-command")!.textContent).toBe("forge.pr");
  });

  it("lets approvers and owners approve or deny, with a reason", () => {
    const c = withApprovals({ ...owner("human:apr", "collaborator"), approver: true }, pending("ap1", 3), pending("ap2", 5));
    const cards = [...c.root.querySelectorAll("ul.approvals li")];
    expect(cards).toHaveLength(2);
    cards[0].querySelector<HTMLButtonElement>('[data-act="approve"]')!.click();
    cards[1].querySelector<HTMLInputElement>('[name="decisionReason"]')!.value = "  wrong branch ";
    c.needs.refresh(); // a typed reason survives a re-render
    c.root.querySelectorAll("ul.approvals li")[1].querySelector<HTMLButtonElement>('[data-act="deny"]')!.click();
    expect(c.acts()).toEqual([{ kind: "decide", approvalId: "ap1", decision: "approved" },
      { kind: "decide", approvalId: "ap2", decision: "denied", reason: "wrong branch" }]);

    const o = withApprovals(owner("human:own", "owner"), pending("ap1", 3));
    expect(o.btn("approve")).not.toBeNull();
  });

  it("offers no decision to others, nor in a sealed room", () => {
    const c = withApprovals(owner("human:col", "collaborator"), pending("ap1", 3));
    expect(c.root.querySelector("ul.approvals li pre")).not.toBeNull();
    expect(c.btn("approve")).toBeNull();
    expect(c.btn("deny")).toBeNull();
    const s = withApprovals(owner("human:own", "owner"));
    s.state.reset({ driver: "human:a", driverEpoch: 4, approvals: [pending("ap1", 3)], sealed: true }, 10);
    s.needs.refresh();
    expect(s.root.querySelector("ul.approvals li pre")).not.toBeNull();
    expect(s.btn("approve")).toBeNull();
  });

  // Review 5.3 I2: policy Decide is the approver flag, whatever the room role.
  it("gives a watcher who approves the cards and their buttons", () => {
    const c = withApprovals({ ...owner("human:wat", "watcher"), approver: true }, pending("ap1", 3));
    c.btn("approve")!.click();
    expect(c.acts()).toEqual([{ kind: "decide", approvalId: "ap1", decision: "approved" }]);
  });

  // R11: a deadline on another day shows its date, not a bare time.
  it("dates a deadline that is not today", () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date(2026, 9, 1, 9, 0));
    try {
      const meta = (due: Date) => approvalCard({ class: "forge.pr", callId: "c", action: {}, expiresAt: due.toISOString() })
        .querySelector(".approval-meta")!.textContent;
      const today = new Date(2026, 9, 1, 10, 30);
      const tomorrow = new Date(2026, 9, 2, 10, 30);
      expect(meta(today)).toBe(`forge.pr · expires 10:30`);
      expect(meta(tomorrow)).toBe(`forge.pr · expires 2 Oct, 10:30`);
    } finally {
      vi.useRealTimers();
    }
  });

  it("drops a card once decided", () => {
    const c = withApprovals(owner("human:own", "owner"), pending("ap1", 3));
    c.state.apply({ v: 1, id: "11", seq: 11, roomId: "r", actor: { kind: "human", id: "human:own" }, type: "approval_decided",
      origin: "client", ts: "2026-09-27T10:00:00Z", redactions: [], payload: { approvalId: "ap1", decision: "approved" } });
    c.needs.refresh();
    expect(c.root.querySelectorAll("ul.approvals li")).toHaveLength(0);
  });

  // R10: a refresh never takes the focus of the reason field the human is in.
  it("keeps the focused reason field across refreshes", () => {
    const c = withApprovals(owner("human:own", "owner"), pending("ap1", 3));
    document.body.append(c.root);
    try {
      const f = c.root.querySelector<HTMLInputElement>('[name="decisionReason"]')!;
      f.focus();
      c.needs.refresh();
      c.state.apply({ v: 1, id: "11", seq: 11, roomId: "r", actor: { kind: "human", id: "human:c" }, type: "message",
        origin: "client", ts: "2026-09-27T10:00:00Z", redactions: [], payload: { kind: "chat", text: "between", delivery: "queued" } });
      c.needs.refresh();
      expect(document.activeElement).toBe(f);
    } finally {
      c.root.remove();
    }
  });
});

describe("the approval card's guidance", () => {
  const mk = (cls: string, who = you, extra: Record<string, unknown> = {}, four?: boolean) => {
    const state = new RoomState(); state.reset({ driver: "human:a", driverEpoch: 1, approvals: [{ ...approval, class: cls, ...extra }] }, 20);
    const root = document.createElement("section");
    const needs = mountNeeds(root, { send: () => true }, state, () => who, { rowFor: () => undefined }, () => four);
    needs.refresh();
    return { root, needs };
  };
  it("says what it wants, why it stopped and what each answer does, per rule code", () => {
    for (const [code, rule] of Object.entries(RULES)) {
      const { root } = mk(code);
      expect(root.querySelector(".approval-intent")?.textContent).toBe(rule.intent);
      expect(root.querySelector(".approval-why")?.textContent).toBe(`Why it stopped: ${rule.why}`);
      const out = [...root.querySelectorAll(".approval-outcomes p")].map((p) => p.textContent);
      expect(out).toEqual([`If you approve: ${rule.approve}`, `If you deny: ${rule.deny}`]);
    }
  });
  it("folds the raw command and action under details, and writes agent text as text", () => {
    const evil = `<img src=x onerror=alert(1)>`;
    const { root } = mk("forge.other", you, { action: { command: evil } });
    const details = root.querySelector("details.approval-details")!;
    expect(details.querySelector("summary")?.textContent).toBe("Details");
    expect(details.querySelector(".approval-command")?.textContent).toBe(evil);
    // What each answer does reads on demand: the card leads with what, why, by when and who.
    expect(details.firstElementChild?.tagName).toBe("SUMMARY");
    expect(details.querySelector(":scope > .approval-outcomes")).not.toBeNull();
    expect(root.querySelector("img")).toBeNull();
    expect(root.querySelector(".approval-intent")?.textContent).not.toContain("img");
  });
  it("shows the deadline, and none when the expiry is missing", () => {
    // A frozen clock: a deadline that crosses midnight prints its date, so "now" must not drift.
    vi.useFakeTimers({ toFake: ["Date"] });
    try {
      vi.setSystemTime(new Date(2026, 10, 5, 10, 0, 0));
      const soon = new Date(2026, 10, 5, 10, 5, 5).toISOString();
      expect(mk("forge.pr", you, { expiresAt: soon }).root.querySelector(".approval-deadline")?.textContent).toMatch(/^Decide by 10:05 \(in 5 min\); if nobody decides: the request expires/);
      expect(mk("forge.pr", you, { expiresAt: "" }).root.querySelector(".approval-deadline")?.textContent).toBe("No deadline.");
    } finally {
      vi.useRealTimers();
    }
  });
  it("shows the date when the deadline falls after midnight", () => {
    vi.useFakeTimers({ toFake: ["Date"] });
    try {
      vi.setSystemTime(new Date(2026, 10, 5, 23, 57, 0));
      const soon = new Date(2026, 10, 6, 0, 2, 5).toISOString();
      expect(mk("forge.pr", you, { expiresAt: soon }).root.querySelector(".approval-deadline")?.textContent).toMatch(/^Decide by 6 Nov, 00:02 \(in 5 min\); if nobody decides: the request expires/);
    } finally {
      vi.useRealTimers();
    }
  });
  it("says you can decide, with the buttons", () => {
    const { root } = mk("forge.pr");
    expect(root.querySelector(".approval-status")?.textContent).toBe("You can decide.");
    expect(root.querySelector('button[data-act="approve"]')).not.toBeNull();
  });
  it("says only approvers decide, with no buttons", () => {
    const { root, needs } = mk("forge.pr", { ...you, role: "collaborator", approver: false });
    expect(root.querySelector(".approval-status")?.textContent).toContain("only approvers decide");
    expect(root.querySelector("button")).toBeNull();
    expect(needs.approvalCounts()).toEqual({ total: 1, mine: 0 });
  });
  it("explains four-eyes to the prompter and hides the buttons; others still decide", () => {
    const { root, needs } = mk("forge.pr", you, { prompters: ["human:a"] }, true);
    expect(root.querySelector(".approval-status")?.textContent).toBe("Waiting for another approver: you prompted this turn (four-eyes).");
    expect(root.querySelector("button")).toBeNull();
    expect(needs.count()).toBe(0);
    const other = mk("forge.pr", { ...you, principal: "human:b" }, { prompters: ["human:a"] }, true);
    expect(other.root.querySelector('button[data-act="approve"]')).not.toBeNull();
  });
  it("focuses the first card for the banner's link", () => {
    const { root, needs } = mk("forge.pr");
    document.body.append(root);
    needs.focusFirst();
    expect(document.activeElement).toBe(root.querySelector("li.approval"));
    root.remove();
  });
});

describe("a need's one action", () => {
  const draw = async (opts: { hands?: NeedHands; driver?: boolean } = {}) => {
    const root = document.createElement("section");
    const sent: Record<string, unknown>[] = [];
    const who = { ...you, driver: opts.driver ?? false };
    const panel = mountNeeds(root, { send: (f) => { sent.push(f); return true; } }, new RoomState(), () => who, { rowFor: () => undefined }, () => undefined,
      { needs: async () => ({ apiVersion: "needs/v1", items: NEED_FIXTURES }), hands: opts.hands });
    await panel.refresh();
    const cards = [...root.querySelectorAll<HTMLElement>("li.need")];
    return { root, panel, sent, cards, act: (i: number) => cards[i].querySelector(".need-act")! };
  };

  it("ends every card in an action: a control, a link out, or a line saying why there is none", async () => {
    const { cards } = await draw({ hands: { openSession: () => {} }, driver: true });
    expect(cards).toHaveLength(NEED_FIXTURES.length);
    for (const c of cards) expect(c.querySelector(".need-act button, .need-act a.need-go, .need-act .need-where"), c.dataset.kind).not.toBeNull();
  });
  it("links the GitHub kinds out, as a button-shaped link, and says where it happens", async () => {
    const { act } = await draw();
    for (const [i, href] of [[0, "https://github.com/o/r/issues/2238"], [1, "https://github.com/o/r/issues/3"], [2, "https://github.com/o/r/pull/2760"],
      [3, "https://github.com/o/r/pull/77"], [4, "https://github.com/o/r/pull/77"]] as const) {
      const a = act(i).querySelector<HTMLAnchorElement>("a.need-go")!;
      expect(a.getAttribute("href")).toBe(href);
      expect([a.target, a.rel]).toEqual(["_blank", "noopener noreferrer"]);
      expect(a.getAttribute("aria-label")).toMatch(/\(opens in a new tab\)$/);
      expect(act(i).querySelector(".need-where")?.textContent).toMatch(/ on GitHub[.:]/);
    }
    expect(act(2).textContent).toContain("Approve the head on the pull request ↗");
    expect(act(2).textContent).toContain("the merge gate reads the approval there");
  });
  it("hands the driver back in one press, for the driver", async () => {
    const { act, sent } = await draw({ driver: true });
    const b = act(6).querySelector<HTMLButtonElement>("button")!;
    expect(b.textContent).toBe("Hand the driver back to the factory");
    b.click();
    expect(sent.at(-1)).toMatchObject({ type: "act", action: { kind: "driver_give", to: "system:factory" } });
    expect(act(7).querySelector("button")).toBeNull(); // a busy room: nothing to press
    expect(act(7).textContent).toMatch(/starts when the other run in the room ends/);
  });
  it("takes a viewer who does not drive to Session › Driver, and a recovery to the close button", async () => {
    const went: string[] = [];
    const { act } = await draw({ hands: { openSession: (to) => went.push(to) } });
    act(6).querySelector<HTMLButtonElement>("button")!.click();
    act(5).querySelector<HTMLButtonElement>('button[data-act="need-close"]')!.click();
    expect(went).toEqual(["driver", "close"]);
    expect(act(5).querySelector("a.need-go")).toBeNull();
  });
  it("a maintainer's recovery card offers both retries on the page behind confirm, and drops the GitHub comment link", () => {
    const retries: boolean[] = [];
    const li = needCard(
      { kind: "recovery", id: "budget-run", what: "the run's budget was spent", issue: 12,
        url: "https://github.com/o/r/issues/12",
        deeper: { workflow: "careful", ceilingMicroUSD: 13_600_000 } },
      { hands: { retry: (deeper) => retries.push(deeper) } },
    );
    expect(li.querySelector(".need-title")?.textContent).toBe("Run this task again?");
    const labels = [...li.querySelectorAll("button")].map((b) => b.textContent);
    expect(labels).toEqual(["Retry", "Run again deeper"]);
    expect(li.querySelector("a.need-go")).toBeNull();
    const deeperBtn = li.querySelector<HTMLButtonElement>('button[data-act="need-retry-deeper"]')!;
    deeperBtn.click(); // first click asks to confirm
    expect(retries).toEqual([]);
    expect(deeperBtn.textContent).toContain("Confirm:");
    deeperBtn.click(); // second click sends the deeper retry
    expect(retries).toEqual([true]);

    const readOnly = needCard(
      { kind: "recovery", id: "budget-run", what: "the run's budget was spent", issue: 12,
        deeper: { workflow: "careful", ceilingMicroUSD: 13_600_000 } },
      { hands: {} },
    );
    expect(readOnly.querySelector("button")).toBeNull();
  });
  // WS6: today's retry and today's stop with discard, named for what they do here.
  it("asks what becomes of a task whose dependency was dropped: start it anyway, or drop it", () => {
    const { root, needs, sent } = mount(new RoomState());
    const dropped = (why: string) => sum([{ kind: "recovery", type: "blocked", act: "retry", id: "dependency_dropped", url: "https://github.com/o/r/issues/13",
      what: "#12 was dropped: a maintainer comments `/factory retry` on issue #13 to start it anyway, or drops the task from its room",
      why: "this task was waiting for it", waitsFor: { issue: 12, why } }]);
    needs.setSummary(dropped("dropped"));
    const card = () => root.querySelector<HTMLElement>("li.need")!;
    const press = (act: string) => { const b = card().querySelector<HTMLButtonElement>(`[data-act="${act}"]`)!; b.click(); b.click(); };
    expect(card().querySelector(".need-title")?.textContent).toBe("#12 was dropped");
    expect(card().querySelector(".need-why")?.textContent).toBe("This task was waiting for it.");
    expect([...card().querySelectorAll(".need-act button")].map((b) => b.textContent)).toEqual(["Start anyway", "Drop this task"]);
    expect([...card().querySelectorAll(".need-starts")].map((b) => b.textContent)).toEqual(
      ["It starts now, without waiting for #12 or any other issue. Cost not known.", "It stops, and its issue closes as not planned."]);
    press("need-retry");
    expect(sent.at(-1)).toMatchObject({ type: "act", action: { kind: "retry" } });
    needs.onAck({ type: "ack", clientSeq: sent.at(-1)!.clientSeq as number, rejected: "conflict" });
    press("need-drop");
    expect(sent.at(-1)).toMatchObject({ type: "act", action: { kind: "cancel", discard: true } });
    needs.setSummary(dropped("missing"));
    expect(card().querySelector(".need-title")?.textContent).toBe("Maku can't find #12 any more");
    // Others wait behind it: a drop takes them too, and says how many.
    const more = dropped("dropped");
    Object.assign(more.needsYou[0], { why: "this task was waiting for it, and 2 more wait behind this one", waitsFor: { issue: 12, why: "dropped", behind: 2 } });
    needs.setSummary(more);
    expect(card().querySelector(".need-why")?.textContent).toBe("This task was waiting for it, and 2 more wait behind this one.");
    expect(card().querySelector('[data-act="need-drop"]')?.textContent).toBe("Drop all 3");
    expect([...card().querySelectorAll(".need-starts")].at(-1)?.textContent).toBe("They stop, and their issues close as not planned.");
    // A room does not name an issue in another repository.
    const other = needCard({ kind: "recovery", id: "dependency_dropped", what: "w", waitsFor: { elsewhere: true, why: "dropped" } }, { hands: { retry() {} } });
    expect(other.querySelector(".need-title")?.textContent).toBe("An issue in another repository was dropped");
    expect(other.querySelector(".need-starts")?.textContent).toBe("It starts now, without waiting for any other issue. Cost not known.");
    // Someone who may start it but not stop it sees one button.
    const one = needCard({ kind: "recovery", id: "dependency_dropped", what: "w", why: "this task was waiting for it", waitsFor: { issue: 12, why: "dropped" } }, { hands: { retry() {} } });
    expect([...one.querySelectorAll("button")].map((b) => b.textContent)).toEqual(["Start anyway"]);
  });
  // A split asks the same of a part that was dropped or reverted.
  it("asks whether a split goes on without a part it lost", () => {
    const card = needCard({ kind: "recovery", type: "blocked", id: "child_dropped", what: "w", why: "it was a part of this task", waitsFor: { issue: 501, why: "reverted" } },
      { hands: { retry() {}, drop() {} } });
    expect(card.querySelector(".need-title")?.textContent).toBe("#501 was reverted");
    expect(card.querySelector(".need-why")?.textContent).toBe("It was a part of this task.");
    expect([...card.querySelectorAll(".need-act button")].map((b) => b.textContent)).toEqual(["Start anyway", "Drop this task"]);
    expect([...card.querySelectorAll(".need-starts")].map((b) => b.textContent)).toEqual(
      ["The other parts go on without #501.", "It stops with its open parts, and their issues close as not planned. What merged stays merged."]);
    expect(ackText({ kind: "retry" }, { kind: "recovery", id: "child_dropped", what: "w", waitsFor: { issue: 501, why: "reverted" } })).toBe("✓ Requested — the other parts go on.");
  });
  it("asks to run an issue that was edited since its project's Start with its new text", () => {
    const edited = needCard({ kind: "recovery", type: "blocked", act: "retry", id: "issue_edited", what: "w", issue: 13 }, { hands: { retry() {} } });
    expect(edited.querySelector(".need-title")?.textContent).toBe("Run it with its new text?");
    expect([...edited.querySelectorAll("button")].map((b) => b.textContent)).toContain("Retry");
  });
  it("a recovery card offers only what the factory takes: no Retry at a held task cap, and no deeper promise without one", () => {
    const retries: boolean[] = [];
    const hands = { retry: (deeper: boolean) => retries.push(deeper), openSession: () => {} };
    const plain = needCard({ kind: "recovery", id: "resume_budget", what: "w", issue: 12 }, { hands });
    expect(plain.querySelector(".need-title")?.textContent).toBe("Run this task again?");
    const held = needCard({ kind: "recovery", id: "budget-task", what: "w", issue: 12, retryHeld: true }, { hands });
    expect(held.querySelector(".need-title")?.textContent).toBe("Close this room?");
    expect(held.querySelector('button[data-act="need-retry"]')).toBeNull();
    expect(held.querySelector('button[data-act="need-close"]')).not.toBeNull();
    expect(held.querySelector(".need-where")?.textContent).toContain("new task");
    expect(held.querySelector("button.primary")?.textContent).toBe("Close the room…"); // the one act left
    const never = needCard({ kind: "recovery", id: "secret_scan_red", what: "a maintainer revokes the leaked key", issue: 12, retryHeld: true,
      url: "https://github.com/o/r/issues/12" }, { hands });
    expect(never.querySelector(".need-title")?.textContent).toBe("The task cannot run again");
    expect(never.querySelector('button[data-act="need-retry"]')).toBeNull();
    expect(never.textContent).not.toContain("cap");
    expect(never.querySelector<HTMLAnchorElement>(".need-act a")?.href).toBe("https://github.com/o/r/issues/12");
    const deeper = needCard({ kind: "recovery", id: "budget-task", what: "w", issue: 12, retryHeld: true,
      deeper: { workflow: "careful" } }, { hands });
    expect(deeper.querySelector(".need-title")?.textContent).toBe("Run this task again, deeper?");
    expect(deeper.querySelector('button[data-act="need-retry"]')).toBeNull();
    expect(deeper.querySelector('button[data-act="need-retry-deeper"]')?.textContent).toBe("Run again deeper");
  });

  // One card, one question, one blue answer; pink is for an act that loses something.
  it("asks a question, with one primary answer and no pink one, on every kind it can answer here", async () => {
    const hands: NeedHands = { openSession() {}, focusCapability() {}, openTeam() {}, retry() {}, answer() {}, split() {}, plan() {} };
    const items = [...NEED_FIXTURES, { kind: "recovery", id: "r", what: "w", deeper: { workflow: "careful" } }, { kind: "question", act: "answer", id: "q", what: "w" },
      { kind: "plan_confirmation", act: "split", id: "s", what: "w" }, { kind: "plan_review", act: "plan", id: "p", what: "w" }, { kind: "mention", id: "m", what: "w" },
      { kind: "capability_approval", id: "c", what: "w" }];
    for (const n of items) {
      const li = needCard(n as NeedItem, { hands, release: () => {} });
      expect(li.querySelector(".need-title")?.textContent, n.kind).toMatch(/\?$/);
      expect(li.querySelectorAll("button.primary").length, n.kind).toBeLessThanOrEqual(1);
      if (li.querySelector(".need-act button")) expect(li.querySelectorAll("button.primary").length, n.kind).toBe(1);
      expect(li.querySelector("button.destructive"), n.kind).toBeNull();
    }
  });

  it("says under each act that starts a run what starts and what it may cost", () => {
    const hands: NeedHands = { openSession() {}, retry() {}, split() {}, plan() {}, answer() {} };
    const lines = (n: Partial<NeedItem>, left?: number) => [...needCard({ id: "x", what: "w", ...n } as NeedItem, { hands, left }).querySelectorAll(".need-starts")].map((e) => e.textContent);
    const recovery = { kind: "recovery", deeper: { workflow: "careful", ceilingMicroUSD: 13_600_000 } };
    expect(lines(recovery, 2_460_000)).toEqual([
      "A new run, same workflow. Up to $2.46, what this task has left.",
      "A new run under the careful workflow. Up to $13.60 for the task.",
      "Nothing runs again.",
    ]);
    // Never nothing: a ceiling the broker does not know is said as such.
    expect(lines({ kind: "recovery", deeper: { workflow: "careful" } })).toEqual([
      "A new run, same workflow. Cost not known.",
      "A new run under the careful workflow. Cost not known.",
      "Nothing runs again.",
    ]);
    expect(lines({ kind: "plan_review", act: "plan" }, 1_000_000)[0]).toBe("The implementer starts. Up to $1.00, what this task has left.");
    expect(lines({ kind: "plan_confirmation", act: "split" })[0]).toBe("Each part is its own task, opened one at a time, on your daily budget. Cost not known.");
    expect(lines({ kind: "question", act: "answer" })).toEqual(["The scoper starts again with your answer. Cost not known."]);
  });

  it("folds the GitHub comment a button here performs, and keeps it in the open where no button does", () => {
    const n = { kind: "recovery", id: "r", issue: 12, url: "https://github.com/o/r/issues/12", what: "a maintainer comments `/factory retry` on issue #12 to run it again, or closes the room" } as NeedItem;
    const li = needCard(n, { hands: { retry() {} } });
    expect(li.querySelector(":scope > .need-what")).toBeNull();
    const fold = li.querySelector<HTMLDetailsElement>("details.need-github")!;
    expect(fold.open).toBe(false);
    expect(fold.querySelector("summary")?.textContent).toBe("Do it from GitHub");
    expect(fold.querySelector("code")?.textContent).toBe("/factory retry");
    expect(fold.querySelector("a")?.getAttribute("href")).toBe("https://github.com/o/r/issues/12");
    const away = needCard(n, { hands: {}, roomActs: new Set() });
    expect(away.querySelector(":scope > .need-what")?.textContent).toContain("/factory retry");
    expect(away.querySelector("details.need-github")).toBeNull();
  });

  it("reads what the task has left from the summary, and only a settled spend", () => {
    const left = (status: Record<string, unknown>) => taskLeft({ status } as never);
    expect(left({ spend: { usedMicroUSD: 2_640_000, limitMicroUSD: 5_100_000 }, spendFinal: true })).toBe(2_460_000);
    expect(left({ spend: { usedMicroUSD: 6_000_000, limitMicroUSD: 5_100_000 }, spendFinal: true })).toBeUndefined();
    expect(left({ spend: { usedMicroUSD: 1, limitMicroUSD: 0 } })).toBeUndefined();
    expect(left({})).toBeUndefined();
    // No price for its runs is not zero dollars; no run at all is.
    expect(left({ run: { id: "ikely2yk" }, spend: { usedMicroUSD: 0, limitMicroUSD: 5_100_000 } })).toBeUndefined();
    expect(left({ run: null, spend: { usedMicroUSD: 0, limitMicroUSD: 5_100_000 } })).toBe(5_100_000);
  });
  it("never links a need back to the room page it sits on", async () => {
    const { root } = await draw({ hands: { openSession: () => {} } });
    expect([...root.querySelectorAll("a")].map((a) => a.getAttribute("href")).filter((h) => h?.startsWith("https://rooms.example/"))).toEqual([]);
  });
  it("keeps a card, and the focus on its button, across frames", async () => {
    const { root, panel, cards } = await draw({ driver: true });
    document.body.append(root);
    const b = cards[6].querySelector<HTMLButtonElement>("button")!;
    b.focus();
    await panel.refresh();
    expect(root.querySelectorAll("li.need")[6]).toBe(cards[6]);
    expect(document.activeElement).toBe(b);
    root.remove();
  });
});

describe("room cards acting on the page (phase G2)", () => {
  const mountWithActs = async (items: NeedItem[], roomActs: string[] | (() => Promise<string[]>)) => {
    const root = document.createElement("section");
    const sent: Record<string, any>[] = [];
    const panel = mountNeeds(root, { send: (f) => { sent.push(f); return true; } }, new RoomState(), () => you,
      { rowFor: () => undefined }, () => undefined,
      { needs: async () => ({ apiVersion: "needs/v1", items }), roomActs });
    await panel.refresh();
    await Promise.resolve();
    // refuse answers the last act with a refusal, which gives the card's buttons back.
    const refuse = (reason = "conflict") => panel.onAck({ type: "ack", clientSeq: sent.at(-1)!.clientSeq, rejected: reason });
    return { root, panel, sent, refuse, acts: () => sent.map((f) => f.action) };
  };

  it("renders a question card with a one-line text box and Answer button, and no GitHub link", async () => {
    const { root, acts } = await mountWithActs([{
      kind: "question", type: "question", act: "answer", id: "3",
      what: "@alice answers the scoper's question on issue #3",
      url: "https://github.com/o/r/issues/3",
      action: { kind: "answer", label: "answer on issue #3", url: "https://github.com/o/r/issues/3" },
    }], ["answer"]);
    const card = root.querySelector<HTMLElement>('li.need[data-kind="question"]')!;
    expect(card.dataset.type).toBe("question");
    expect(card.querySelector("a.need-go")).toBeNull();
    const input = card.querySelector<HTMLInputElement>('input[name="answer"]')!;
    const btn = card.querySelector<HTMLButtonElement>('button[data-act="need-answer"]')!;
    expect(input.getAttribute("aria-label")).toBeTruthy();
    expect(input.autocomplete).toBe("off");
    expect(btn.textContent).toBe("Answer");
    btn.click(); // blank sends nothing
    expect(acts()).toEqual([]);
    input.value = "use PostgreSQL 16";
    btn.click();
    expect(acts()).toEqual([{ kind: "answer", text: "use PostgreSQL 16" }]);
  });

  it("renders a split (plan_confirmation) card with Accept the split and Run it whole, naming the charge, and no GitHub link", async () => {
    const { root, acts, refuse } = await mountWithActs([{
      kind: "plan_confirmation", type: "plan", act: "split", id: "2238",
      what: "the scoper proposes splitting issue #2238",
      url: "https://github.com/o/r/issues/2238",
      action: { kind: "comment", label: "comment on the issue", url: "https://github.com/o/r/issues/2238" },
    }], ["split"]);
    const card = root.querySelector<HTMLElement>('li.need[data-kind="plan_confirmation"]')!;
    expect(card.dataset.type).toBe("plan");
    expect(card.querySelector("a.need-go")).toBeNull();
    const accept = card.querySelector<HTMLButtonElement>('button[data-act="need-split-accept"]')!;
    const decline = card.querySelector<HTMLButtonElement>('button[data-act="need-split-decline"]')!;
    expect(accept.textContent).toBe("Accept the split");
    expect(decline.textContent).toBe("Run it whole");
    expect(card.querySelector(".need-starts")?.textContent).toMatch(/daily budget/i);
    accept.click();
    refuse();
    decline.click();
    expect(acts()).toEqual([{ kind: "split", decision: "accept" }, { kind: "split", decision: "decline" }]);
  });

  it("renders a plan_review card with Approve, Revise (with one-line note) and Split, and no GitHub link", async () => {
    const { root, acts, refuse, panel } = await mountWithActs([{
      kind: "plan_review", type: "plan", act: "plan", id: "55",
      what: "the author or a maintainer reviews the proposed plan on issue #55",
      url: "https://github.com/o/r/issues/55",
      action: { kind: "plan", label: "review the plan on the issue", url: "https://github.com/o/r/issues/55" },
    }], ["plan"]);
    expect(panel.offers("plan")).toBe(true); // the strip's Next folds its commands (gcp-0, 2026-11-25)
    expect(panel.offers("retry")).toBe(false);
    const card = root.querySelector<HTMLElement>('li.need[data-kind="plan_review"]')!;
    expect(card.dataset.type).toBe("plan");
    expect(card.querySelector("a.need-go")).toBeNull();
    const approve = card.querySelector<HTMLButtonElement>('button[data-act="need-plan-approve"]')!;
    const note = card.querySelector<HTMLInputElement>('input[name="planNote"]')!;
    const revise = card.querySelector<HTMLButtonElement>('button[data-act="need-plan-revise"]')!;
    const split = card.querySelector<HTMLButtonElement>('button[data-act="need-plan-split"]')!;
    expect([approve.textContent, revise.textContent, split.textContent]).toEqual(["Approve", "Revise", "Split"]);
    expect(note.getAttribute("aria-label")).toBeTruthy();
    expect(note.autocomplete).toBe("off");
    approve.click();
    refuse();
    revise.click(); // empty note sends nothing
    note.value = "keep the API backwards-compatible";
    revise.click();
    refuse();
    split.click();
    expect(acts()).toEqual([
      { kind: "plan", decision: "approve" },
      { kind: "plan", decision: "revise", note: "keep the API backwards-compatible" },
      { kind: "plan", decision: "split" },
    ]);
  });

  it("renders a recovery card with Retry and Run again deeper when retry is enabled, and no GitHub link", async () => {
    const { root, acts, refuse } = await mountWithActs([{
      kind: "recovery", type: "failed", act: "retry", id: "budget_reached", issue: 12,
      what: "the run's budget was spent",
      url: "https://github.com/o/r/issues/12",
      deeper: { workflow: "careful", ceilingMicroUSD: 13_600_000 },
      action: { kind: "retry", label: "retry the task or close the room", url: "https://rooms.example/r/3kq7x2ma" },
    }], ["retry"]);
    const card = root.querySelector<HTMLElement>('li.need[data-kind="recovery"]')!;
    expect(card.dataset.type).toBe("failed");
    expect(card.querySelector("a.need-go")).toBeNull();
    const retry = card.querySelector<HTMLButtonElement>('button[data-act="need-retry"]')!;
    const deeper = card.querySelector<HTMLButtonElement>('button[data-act="need-retry-deeper"]')!;
    expect(retry.textContent).toBe("Retry");
    expect(deeper.textContent).toBe("Run again deeper");
    expect(card.textContent).toContain("Up to $13.60 for the task.");
    retry.click(); retry.click();
    refuse();
    deeper.click(); deeper.click();
    expect(acts()).toEqual([{ kind: "retry" }, { kind: "retry", deeper: true }]);
  });

  const planItem: NeedItem = {
    kind: "plan_review", type: "plan", act: "plan", id: "55", what: "review the plan on issue #55",
    url: "https://github.com/o/r/issues/55", action: { kind: "plan", label: "review the plan", url: "https://github.com/o/r/issues/55" },
  };
  const planCard = (root: HTMLElement) => root.querySelector<HTMLElement>('li.need[data-kind="plan_review"]')!;
  const ack = (root: HTMLElement) => planCard(root).querySelector<HTMLElement>(".need-ack")!;

  it("disables an act's controls in flight, then replaces them with the accepted status in place", async () => {
    const { root, panel, sent } = await mountWithActs([planItem], ["plan"]);
    const card = planCard(root);
    expect(ack(root).getAttribute("role")).toBe("status");
    expect(ack(root).getAttribute("aria-live")).toBe("polite");
    const approve = card.querySelector<HTMLButtonElement>('button[data-act="need-plan-approve"]')!;
    approve.click();
    approve.click(); // in flight: a second press sends nothing
    expect(sent).toHaveLength(1);
    expect(approve.disabled).toBe(true);
    expect(card.querySelector<HTMLInputElement>('input[name="planNote"]')!.disabled).toBe(true);
    expect(card.dataset.ack).toBe("sending");
    panel.onAck({ type: "ack", clientSeq: sent[0].clientSeq });
    expect(planCard(root)).toBe(card); // in place
    expect(card.dataset.ack).toBe("accepted");
    expect(card.querySelector<HTMLElement>(".need-act")!.hidden).toBe(true);
    expect(ack(root).textContent).toBe("✓ Approved by you — the implementer starts next.");
  });

  it("says a revision was sent once the broker takes it", async () => {
    const { root, panel, sent } = await mountWithActs([planItem], ["plan"]);
    planCard(root).querySelector<HTMLInputElement>('input[name="planNote"]')!.value = "smaller steps";
    planCard(root).querySelector<HTMLButtonElement>('button[data-act="need-plan-revise"]')!.click();
    panel.onAck({ type: "ack", clientSeq: sent[0].clientSeq });
    expect(ack(root).textContent).toBe("↻ Revision sent — the scoper is re-planning.");
  });

  it("re-renders a recovery card when drop capability changes and passes actionKind to rejection()", () => {
    const root = document.createElement("section");
    const sent: Record<string, any>[] = [];
    const viewer = { ...you, role: "collaborator" };
    const panel = mountNeeds(root, { send: (f) => { sent.push(f); return true; } }, new RoomState(), () => viewer,
      { rowFor: () => undefined }, () => undefined, { roomActs: ["retry"] });
    const dropped = sum([{
      kind: "recovery", type: "blocked", act: "retry", id: "dependency_dropped", url: "https://github.com/o/r/issues/13",
      what: "#12 was dropped", why: "this task was waiting for it", waitsFor: { issue: 12, why: "dropped" },
    }]);
    panel.setSummary(dropped);
    // Collaborator without stop roomAct gets Start anyway, not Drop.
    expect([...root.querySelectorAll<HTMLButtonElement>(".need-act button")].map((b) => b.dataset.act)).toEqual(["need-retry"]);

    // Switching role to owner enables drop: the card cache key includes !!c.hands.drop so it re-renders.
    viewer.role = "owner";
    panel.refresh();
    expect([...root.querySelectorAll<HTMLButtonElement>(".need-act button")].map((b) => b.dataset.act)).toEqual(["need-retry", "need-drop"]);

    // Retry refusal uses retry's narrower copy.
    const retryBtn = root.querySelector<HTMLButtonElement>('[data-act="need-retry"]')!;
    retryBtn.click(); retryBtn.click();
    panel.onAck({ type: "ack", clientSeq: sent.at(-1)!.clientSeq, rejected: "not_maintainer" });
    expect(root.querySelector(".need-ack")!.textContent).toBe(rejection("not_maintainer", "retry"));

    // Drop refusal uses cancel's copy (not retry's narrower copy).
    const dropBtn = root.querySelector<HTMLButtonElement>('[data-act="need-drop"]')!;
    dropBtn.click(); dropBtn.click();
    panel.onAck({ type: "ack", clientSeq: sent.at(-1)!.clientSeq, rejected: "not_maintainer" });
    expect(root.querySelector(".need-ack")!.textContent).toBe(rejection("not_maintainer", "cancel"));
    expect(root.querySelector(".need-ack")!.textContent).not.toBe(rejection("not_maintainer", "retry"));
  });

  it("shows a refusal's reason inline and gives the buttons back", async () => {
    const { root, refuse } = await mountWithActs([planItem], ["plan"]);
    const approve = planCard(root).querySelector<HTMLButtonElement>('button[data-act="need-plan-approve"]')!;
    approve.click();
    refuse("not_permitted");
    expect(planCard(root).dataset.ack).toBe("refused");
    expect(approve.disabled).toBe(false);
    expect(planCard(root).querySelector<HTMLElement>(".need-act")!.hidden).toBe(false);
    expect(ack(root).textContent).toBe(rejection("not_permitted"));
  });

  it("says when an act was not sent at all", async () => {
    const root = document.createElement("section");
    const panel = mountNeeds(root, { send: () => false }, new RoomState(), () => you, { rowFor: () => undefined }, () => undefined,
      { needs: async () => ({ apiVersion: "needs/v1", items: [planItem] }), roomActs: ["plan"] });
    await panel.refresh();
    planCard(root).querySelector<HTMLButtonElement>('button[data-act="need-plan-approve"]')!.click();
    expect(ack(root).textContent).toBe(notSentText);
  });

  describe("with the clock in hand", () => {
    beforeEach(() => vi.useFakeTimers());
    afterEach(() => vi.useRealTimers());

    it("warns when an accepted act has not moved the task after 30 s", async () => {
      const { root, panel, sent } = await mountWithActs([planItem], ["plan"]);
      planCard(root).querySelector<HTMLButtonElement>('button[data-act="need-plan-approve"]')!.click();
      panel.onAck({ type: "ack", clientSeq: sent[0].clientSeq });
      vi.advanceTimersByTime(stallAfter - 1);
      expect(planCard(root).querySelector(".need-ack-stalled")).toBeNull();
      vi.advanceTimersByTime(1);
      expect(planCard(root).dataset.ack).toBe("stalled");
      expect(planCard(root).querySelector(".need-ack-stalled")?.textContent).toBe(stalledText);
      expect(ack(root).textContent).toContain("✓ Approved by you");
    });

    it("drops the status when the task moves: the card's item changes", async () => {
      let items = [planItem];
      const root = document.createElement("section");
      const sent: Record<string, any>[] = [];
      const panel = mountNeeds(root, { send: (f) => { sent.push(f); return true; } }, new RoomState(), () => you,
        { rowFor: () => undefined }, () => undefined, { needs: async () => ({ apiVersion: "needs/v1", items }), roomActs: ["plan"] });
      await panel.refresh();
      planCard(root).querySelector<HTMLButtonElement>('button[data-act="need-plan-approve"]')!.click();
      panel.onAck({ type: "ack", clientSeq: sent[0].clientSeq });
      items = [];
      vi.advanceTimersByTime(5000); // the route's cadence
      await panel.refresh();
      vi.advanceTimersByTime(stallAfter);
      expect(root.querySelector(".need-ack-stalled")).toBeNull();
      expect(root.querySelector('li.need[data-kind="plan_review"]')).toBeNull();
      // The card left because the task moved: what moved it stays, for a while, then goes.
      expect(root.querySelector("li.needs-settled")?.textContent).toBe("✓ Approved by you — the implementer starts next.");
      expect(root.hidden).toBe(false);
      vi.advanceTimersByTime(settledFor);
      await panel.refresh();
      expect(root.querySelector("li.needs-settled")).toBeNull();
    });

    it("gives the buttons back when the broker never answers", async () => {
      const { root } = await mountWithActs([planItem], ["plan"]);
      const approve = planCard(root).querySelector<HTMLButtonElement>('button[data-act="need-plan-approve"]')!;
      approve.click();
      vi.advanceTimersByTime(stallAfter);
      expect(approve.disabled).toBe(false);
      expect(ack(root).textContent).toBe(unansweredText);
    });
  });

  it("a card whose act is not enabled keeps its link to GitHub, and merge/review always link to GitHub", async () => {
    const items: NeedItem[] = [
      { kind: "question", type: "question", act: "answer", id: "3", what: "answer #3", url: "https://github.com/o/r/issues/3",
        action: { kind: "answer", label: "answer on issue #3", url: "https://github.com/o/r/issues/3" } },
      { kind: "plan_confirmation", type: "plan", act: "split", id: "4", what: "confirm split #4", url: "https://github.com/o/r/issues/4",
        action: { kind: "comment", label: "comment on the issue", url: "https://github.com/o/r/issues/4" } },
      { kind: "plan_review", type: "plan", act: "plan", id: "5", what: "review plan #5", url: "https://github.com/o/r/issues/5",
        action: { kind: "plan", label: "review the plan on the issue", url: "https://github.com/o/r/issues/5" } },
      { kind: "recovery", type: "failed", act: "retry", id: "budget_reached", what: "retry #6", url: "https://github.com/o/r/issues/6",
        action: { kind: "retry", label: "retry on issue #6", url: "https://rooms.example/r/3kq7x2ma" } },
    ];
    const disabled = await mountWithActs(items, []);
    for (const card of disabled.root.querySelectorAll<HTMLElement>("li.need")) {
      expect(card.querySelector("a.need-go")?.getAttribute("href"), card.dataset.kind).toMatch(/^https:\/\/github\.com\//);
      expect(card.querySelector("button"), card.dataset.kind).toBeNull();
    }

    // merge and review always keep their GitHub link even when all roomActs are enabled.
    const githubOnly = await mountWithActs([
      { kind: "merge", type: "review", id: "7", what: "merge PR #7", url: "https://github.com/o/r/pull/7",
        action: { kind: "merge", label: "open the pull request", url: "https://github.com/o/r/pull/7" } },
      { kind: "review", type: "review", id: "8", what: "review PR #8", url: "https://github.com/o/r/pull/8",
        action: { kind: "review", label: "review PR #8", url: "https://github.com/o/r/pull/8" } },
    ], ["answer", "split", "plan", "retry", "stop"]);
    for (const card of githubOnly.root.querySelectorAll<HTMLElement>("li.need")) {
      expect(card.querySelector("a.need-go")?.getAttribute("href"), card.dataset.kind).toMatch(/^https:\/\/github\.com\//);
      expect(card.querySelector("button"), card.dataset.kind).toBeNull();
    }
  });
});

describe("an expired approval", () => {
  afterEach(() => vi.useRealTimers());
  const due = new Date(2026, 10, 11, 16, 30, 0);
  const mount2 = (extra: Record<string, unknown> = {}) => {
    const state = new RoomState(); state.reset({ driver: "human:a", driverEpoch: 1, approvals: [{ ...approval, expiresAt: due.toISOString(), ...extra }] }, 20);
    const root = document.createElement("section");
    const needs = mountNeeds(root, { send: () => true }, state, () => you, { rowFor: () => undefined });
    needs.refresh();
    return { root, needs };
  };
  it("is built expired past the deadline: the word, the sentence, no decision, details kept", () => {
    vi.useFakeTimers(); vi.setSystemTime(new Date(2026, 10, 11, 16, 31, 0));
    const { root, needs } = mount2();
    const card = root.querySelector<HTMLElement>("li.approval")!;
    expect(card.dataset.state).toBe("expired");
    expect(card.querySelector(".approval-deadline")?.textContent).toBe("Expired");
    expect(card.querySelector(".approval-status")?.textContent).toBe("No one decided by 16:30, so the agent was told no. It can ask again.");
    expect(card.querySelector("button")).toBeNull();
    expect(card.querySelector("input")).toBeNull();
    expect(card.querySelector("details.approval-details")).not.toBeNull();
    expect(needs.count()).toBe(0);
    expect(needs.approvalCounts()).toEqual({ total: 0, mine: 0 });
    // Nobody is awaited any more: the heading says what happened, not "Waiting for an approver".
    expect(root.querySelector("h2")?.textContent).toBe("Expired: no one decided");
  });
  it("keeps the waiting heading while a live approval sits beside an expired one", () => {
    vi.useFakeTimers(); vi.setSystemTime(new Date(2026, 10, 11, 16, 31, 0));
    const state = new RoomState();
    state.reset({ driver: "human:a", driverEpoch: 1, approvals: [{ ...approval, expiresAt: due.toISOString() },
      { ...approval, approvalId: "01M4B", callId: "c10", expiresAt: "2099-10-15T15:18:52Z" }] }, 20);
    const root = document.createElement("section");
    const needs = mountNeeds(root, { send: () => true }, state, () => ({ ...you, approver: false, role: "collaborator" }), { rowFor: () => undefined });
    needs.refresh();
    expect(root.querySelector("h2")?.textContent).toBe("Waiting for an approver");
  });
  it("takes the status line's link to the live card, past an older expired one", () => {
    vi.useFakeTimers(); vi.setSystemTime(new Date(2026, 10, 11, 16, 31, 0));
    const state = new RoomState();
    state.reset({ driver: "human:a", driverEpoch: 1, approvals: [{ ...approval, expiresAt: due.toISOString() },
      { ...approval, approvalId: "01M4B", callId: "c10", seq: 15, expiresAt: "2099-10-15T15:18:52Z" }] }, 20);
    const root = document.createElement("section");
    const needs = mountNeeds(root, { send: () => true }, state, () => you, { rowFor: () => undefined });
    needs.refresh();
    document.body.append(root);
    try {
      const [first, second] = root.querySelectorAll<HTMLElement>("li.approval");
      expect(first.dataset.state).toBe("expired");
      needs.focusFirst();
      expect(document.activeElement).toBe(second);
    } finally { root.remove(); }
  });
  it("hands the focus to the card when the deadline takes the focused button away", () => {
    vi.useFakeTimers(); vi.setSystemTime(new Date(2026, 10, 11, 16, 29, 59));
    const { root, needs } = mount2();
    document.body.append(root);
    try {
      const card = root.querySelector<HTMLElement>("li.approval")!;
      card.querySelector<HTMLButtonElement>('button[data-act="approve"]')!.focus();
      vi.setSystemTime(due); needs.refresh();
      expect(card.querySelector("button")).toBeNull();
      expect(document.activeElement).toBe(card);
      expect(card.tabIndex).toBe(-1);
    } finally { root.remove(); }
  });
  it("is unchanged before the deadline, and flips in place at it", () => {
    vi.useFakeTimers(); vi.setSystemTime(new Date(2026, 10, 11, 16, 29, 59));
    const { root, needs } = mount2();
    const card = root.querySelector<HTMLElement>("li.approval")!;
    const details = card.querySelector("details")!;
    expect(card.dataset.state).toBeUndefined();
    expect(card.querySelector(".approval-status")?.textContent).toBe("You can decide.");
    expect(card.querySelector('button[data-act="approve"]')).not.toBeNull();
    expect(needs.count()).toBe(1);
    vi.setSystemTime(due); needs.refresh();
    expect(root.querySelector("li.approval")).toBe(card);
    expect(card.querySelector("details")).toBe(details);
    expect(card.dataset.state).toBe("expired");
    expect(card.querySelector("button")).toBeNull();
    expect(card.querySelector(".approval-status")?.textContent).toContain("No one decided by 16:30");
    expect(needs.count()).toBe(0);
  });
  it("leaves when the broker's approval_decided lands", () => {
    vi.useFakeTimers(); vi.setSystemTime(new Date(2026, 10, 11, 16, 31, 0));
    const state = new RoomState(); state.reset({ driver: "human:a", driverEpoch: 1, approvals: [{ ...approval, expiresAt: due.toISOString() }] }, 20);
    const root = document.createElement("section");
    const needs = mountNeeds(root, { send: () => true }, state, () => you, { rowFor: () => undefined });
    needs.refresh();
    state.apply({ v: 1, id: "x", seq: 21, roomId: "r", actor: { kind: "system", id: "system:broker" }, type: "approval_decided", origin: "broker",
      ts: "2026-11-11T15:31:00Z", redactions: [], payload: { approvalId: "01M4A", decision: "expired" } });
    needs.refresh();
    expect(root.querySelector("li.approval")).toBeNull();
  });
});

describe("where a need's action happens", () => {
  const card = async (n: Partial<NeedItem> & { kind: string }) => {
    const root = document.createElement("section");
    const item = { id: "1", what: "w", url: "https://github.com/o/r/pull/1", ...n } as NeedItem;
    const panel = mountNeeds(root, { send: () => true }, new RoomState(), () => you, { rowFor: () => undefined }, () => undefined,
      { needs: async () => ({ apiVersion: "needs/v1", items: [item] }) });
    await panel.refresh();
    return root.querySelector(".need-where")?.textContent;
  };
  it("says one line per kind", async () => {
    expect(await card({ kind: "merge" })).toBe("Merging happens on GitHub.");
    expect(await card({ kind: "review" })).toBe("Reviewing happens on GitHub.");
    expect(await card({ kind: "question" })).toBe("Answer it on GitHub.");
    expect(await card({ kind: "failed_check" })).toBe("Fix it on GitHub.");
    expect(await card({ kind: "plan_confirmation" })).toBe("Confirm it on GitHub.");
    expect(await card({ kind: "mystery" })).toBe("This happens on GitHub.");
    expect(await card({ kind: "merge", approve: true })).toBe("Approve the pull request on GitHub: the merge gate reads the approval there.");
  });
  it("never says the room has no button, in any source or preview file", () => {
    const files = (dir: string): string[] => readdirSync(join(__dirname, dir), { withFileTypes: true })
      .flatMap((e) => (e.isDirectory() ? files(join(dir, e.name)) : /\.(ts|js|html|css)$/.test(e.name) ? [join(dir, e.name)] : []));
    const all = [...files("../src"), ...files("../preview")];
    expect(all.length).toBeGreaterThan(10);
    expect(all.filter((f) => readFileSync(join(__dirname, f), "utf8").includes("no button for it"))).toEqual([]);
  });
});

describe("the dock never hides a decision", () => {
  const css = readFileSync(join(__dirname, "../src/app.css"), "utf8");
  // The bodies of every `@media (max-width: 640px) {…}` block, braces balanced, and the rest.
  const split = () => {
    const head = "@media (max-width: 640px)";
    let rest = css; const phone: string[] = [];
    for (let i = rest.indexOf(head); i >= 0; i = rest.indexOf(head)) {
      const open = rest.indexOf("{", i);
      let depth = 1, j = open + 1;
      for (; j < rest.length && depth; j++) depth += rest[j] === "{" ? 1 : rest[j] === "}" ? -1 : 0;
      phone.push(rest.slice(open + 1, j - 1));
      rest = rest.slice(0, i) + rest.slice(j);
    }
    return { phone: phone.join("\n"), rest };
  };
  it("reserves the dock's height under the body on a phone only, and beside the cards at every width", () => {
    const { phone, rest } = split();
    expect(phone).toMatch(/\.room-body \{[^}]*padding-bottom: var\(--dock-h/);
    expect(rest).not.toMatch(/\.room-body \{[^}]*padding-bottom: var\(--dock-h/);
    // Scrolled to, a card clears the dock by the root's scroll padding, not by a margin of its own.
    expect(css).toMatch(/:root \{ scroll-padding-block: [^}]*var\(--dock-h/);
    expect(css).toMatch(/\.page-header, \.page-dock \{ position: sticky; \}/);
    expect(css).not.toContain("Static, not sticky");
  });
});

describe("the plan-review card shows the proposed plan (gcp-0, 2026-11-25)", () => {
  const item = { kind: "plan_review", type: "plan", act: "plan", id: "55", room: "3kq7x2ma",
    what: "the author or a maintainer reviews the proposed plan on issue #55", url: "https://github.com/o/r/issues/55" } as NeedItem;
  const plan = { task: "Fix the dead links in docs/", steps: ["Replace each link"], touches: ["docs/a.md"],
    acceptance: [{ check: "task docs", proves: "every link resolves" }] };
  it("folds the scoper's plan under the card's sentence, as text", () => {
    const li = needCard(item, { hands: {}, plan: { ...plan, task: "<img src=x onerror=alert(1)>" } });
    const fold = li.querySelector<HTMLDetailsElement>("details.need-plan")!;
    expect(fold.open).toBe(false);
    expect(fold.querySelector("summary")?.textContent).toBe("The proposed plan");
    expect(fold.querySelector("img")).toBeNull();
    expect(fold.textContent).toContain("<img src=x onerror=alert(1)>");
    expect([...fold.querySelectorAll("li")].map((x) => x.textContent)).toEqual(["Replace each link", "docs/a.md", "task docs — every link resolves"]);
    expect(li.querySelector(".need-what")!.compareDocumentPosition(fold) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });
  it("says what the plan assumes, before its steps", () => {
    const li = needCard(item, { hands: {}, plan: { ...plan, assumptions: ["Runbook 08 replaces 07."] } });
    expect(li.querySelector(".need-plan-head")?.textContent).toBe("It assumes");
    expect(li.querySelector("details.need-plan li")?.textContent).toBe("Runbook 08 replaces 07.");
  });
  it("takes the plan from the room's summary", () => {
    const { root, needs } = mount();
    const s = sum([{ kind: "plan_review", id: "55", what: item.what, url: item.url! }]);
    s.status.proposedPlan = plan;
    needs.setSummary(s);
    expect(root.querySelector("li.need details.need-plan .need-plan-task")?.textContent).toBe("Fix the dead links in docs/");
  });
  it("shows no fold without a plan, nor on another kind", () => {
    expect(needCard(item, { hands: {} }).querySelector("details.need-plan")).toBeNull();
    expect(needCard({ ...item, kind: "question" }, { hands: {}, plan }).querySelector("details.need-plan")).toBeNull();
  });
});

describe("exact-head GitHub approve button (D2/D3)", () => {
  const head = "3f9c1e2a4b5d6e7f8091a2b3c4d5e6f708192a3b";
  const mergeNeed: Summary["needsYou"][number] = {
    kind: "merge", id: "42", head, approve: true,
    what: "a maintainer approves PR #42", url: "https://github.com/Smana/maku/pull/42",
  };
  const mergeSum = (approvable = true): Summary => ({
    ...sum([mergeNeed]),
    status: {
      phase: "AwaitingHuman", run: null, budget: null,
      pr: { number: 42, url: "https://github.com/Smana/maku/pull/42", head, approvable },
      issue: null, lastVerdict: null,
    },
  });

  it("hides the button when githubApprove is off", () => {
    const root = document.createElement("section");
    const needs = mountNeeds(root, { send: () => true }, new RoomState(), () => you,
      { rowFor: () => undefined }, () => undefined, { roomId: "abcdef23", githubApprove: false });
    needs.setSummary(mergeSum(true));
    expect(root.querySelector('button[data-act="github-approve"]')).toBeNull();
  });

  it("disables Approve <short> while a run is in progress or pr.approvable is false", () => {
    const state = new RoomState();
    state.apply({ v: 1, id: "e1", roomId: "abcdef23", seq: 1, ts: "2026-12-18T10:00:00Z", origin: "broker", redactions: [], actor: { kind: "system", id: "system:broker" }, type: "participant", payload: { principal: "agent:r1", change: "joined", role: "reviewer" } });
    const root = document.createElement("section");
    const needs = mountNeeds(root, { send: () => true }, state, () => you,
      { rowFor: () => undefined }, () => undefined, { roomId: "abcdef23", githubApprove: true });
    needs.setSummary(mergeSum(true));
    const btn = root.querySelector<HTMLButtonElement>('button[data-act="github-approve"]')!;
    expect(btn).not.toBeNull();
    expect(btn.textContent).toBe("Approve 3f9c1e2");
    expect(btn.disabled).toBe(true);
    expect(root.textContent).toContain("Wait for the current run to finish before approving.");

    // When the run ends and pr.approvable is true, the button enables.
    state.apply({ v: 1, id: "e2", roomId: "abcdef23", seq: 2, ts: "2026-12-18T10:01:00Z", origin: "broker", redactions: [], actor: { kind: "system", id: "system:broker" }, type: "participant", payload: { principal: "agent:r1", change: "left", role: "reviewer" } });
    needs.refresh();
    const enabled = root.querySelector<HTMLButtonElement>('button[data-act="github-approve"]')!;
    expect(enabled.disabled).toBe(false);

    // When pr.approvable is false, the button stays disabled even with no agent present.
    needs.setSummary(mergeSum(false));
    expect(root.querySelector<HTMLButtonElement>('button[data-act="github-approve"]')!.disabled).toBe(true);
  });

  it("POSTs {room, head, surface} to /approve/github/start and navigates to authorizeURL", async () => {
    const origGo = nav.go;
    const went: string[] = [];
    nav.go = (u: string) => { went.push(u); };
    try {
      const calls: { url: string; body: string }[] = [];
      const fakeFetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
        calls.push({ url: String(input), body: String(init?.body ?? "") });
        return new Response(JSON.stringify({ authorizeURL: "https://github.com/login/oauth/authorize?state=st" }), {
          status: 200, headers: { "Content-Type": "application/json" },
        });
      }) as typeof fetch;
      const root = document.createElement("section");
      const needs = mountNeeds(root, { send: () => true }, new RoomState(), () => you,
        { rowFor: () => undefined }, () => undefined, { roomId: "abcdef23", githubApprove: true, get: fakeFetch });
      needs.setSummary(mergeSum(true));
      root.querySelector<HTMLButtonElement>('button[data-act="github-approve"]')!.click();
      await vi.waitFor(() => expect(went).toEqual(["https://github.com/login/oauth/authorize?state=st"]));
      expect(calls).toEqual([{ url: "/approve/github/start", body: JSON.stringify({ room: "abcdef23", head, surface: "web" }) }]);
    } finally {
      nav.go = origGo;
    }
  });

  it("shows inline refusal and re-enables button when /approve/github/start refuses", async () => {
    const fakeFetch = (async () => new Response(JSON.stringify({ error: "head_moved", message: "a new commit arrived: read it" }), {
      status: 409, headers: { "Content-Type": "application/json" },
    })) as typeof fetch;
    const root = document.createElement("section");
    const needs = mountNeeds(root, { send: () => true }, new RoomState(), () => you,
      { rowFor: () => undefined }, () => undefined, { roomId: "abcdef23", githubApprove: true, get: fakeFetch });
    needs.setSummary(mergeSum(true));
    const btn = root.querySelector<HTMLButtonElement>('button[data-act="github-approve"]')!;
    btn.click();
    await vi.waitFor(() => expect(root.querySelector(".need-ack")?.textContent).toBe("a new commit arrived: read it"));
    expect(btn.disabled).toBe(false);
  });
});

describe("where to look first on merge and review cards", () => {
  const lines = ["Outside the issue's scope: `go.mod`", "Largest change: `cmd/main.go` (+12 −3)", "<img src=x onerror=alert(1)>"];
  const makeNeed = (kind: "merge" | "review" | "question"): NeedItem => ({
    kind, id: "12", what: "check PR #12", url: "https://github.com/o/r/pull/12",
  });

  it("renders .need-look-first with code spans as text for merge and review cards", () => {
    for (const kind of ["merge", "review"] as const) {
      const card = needCard(makeNeed(kind), { hands: {}, lookFirst: lines });
      const box = card.querySelector(".need-look-first");
      expect(box, kind).not.toBeNull();
      expect(box!.querySelector(".need-look-first-head")?.textContent).toBe("Where to look first");
      const items = [...box!.querySelectorAll("li")];
      expect(items).toHaveLength(3);
      expect(items[0].querySelector("code")?.textContent).toBe("go.mod");
      expect(items[1].querySelector("code")?.textContent).toBe("cmd/main.go");
      expect(items[2].textContent).toBe("<img src=x onerror=alert(1)>");
      expect(items[2].querySelector("img")).toBeNull();
    }
  });

  it("omits .need-look-first when empty or for other card kinds", () => {
    expect(needCard(makeNeed("merge"), { hands: {} }).querySelector(".need-look-first")).toBeNull();
    expect(needCard(makeNeed("review"), { hands: {}, lookFirst: [] }).querySelector(".need-look-first")).toBeNull();
    expect(needCard(makeNeed("question"), { hands: {}, lookFirst: lines }).querySelector(".need-look-first")).toBeNull();
  });

  it("reads status.pr.lookFirst in mountNeeds and updates when it changes", () => {
    const { root, needs } = mount();
    const s = sum([{ kind: "merge", id: "12", what: "merge PR #12", url: "https://github.com/o/r/pull/12" }]);
    s.status.pr = { number: 12, url: "https://github.com/o/r/pull/12", lookFirst: [lines[0]] };
    needs.setSummary(s);
    expect([...root.querySelectorAll(".need-look-first li")].map((li) => li.textContent)).toEqual(["Outside the issue's scope: go.mod"]);
    s.status.pr = { number: 12, url: "https://github.com/o/r/pull/12", lookFirst: lines.slice(0, 2) };
    needs.setSummary(s);
    expect([...root.querySelectorAll(".need-look-first li")].map((li) => li.textContent)).toEqual([
      "Outside the issue's scope: go.mod",
      "Largest change: cmd/main.go (+12 −3)",
    ]);
    s.status.pr = { number: 12, url: "https://github.com/o/r/pull/12" };
    needs.setSummary(s);
    expect(root.querySelector(".need-look-first")).toBeNull();
  });
});
