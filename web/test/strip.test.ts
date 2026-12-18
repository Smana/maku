import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { afterEach, describe, expect, it, vi } from "vitest";
import { budgetMeter, firstSentence, fmtTokens, mountStrip, plainText, shortPrincipal, type StripInput } from "../src/strip";
import type { Summary } from "../src/summary";

const summary = (over: Partial<Summary["status"]> = {}): Summary => ({
  apiVersion: "summary/v1", room: "3kq7x2ma", url: "https://rooms.example/r/3kq7x2ma",
  status: { phase: "Implementing", run: { id: "ikely2yk", role: "implementer", startedAt: "2026-10-04T14:00:02Z" },
    budget: { usedTokens: 189093, limitTokens: 1500000 }, pr: { number: 77, url: "https://github.com/o/r/pull/77" },
    issue: { number: 74, url: "https://github.com/o/r/issues/74", title: "Chat view: pair tool calls" }, lastVerdict: null,
    reason: "the policy needs a maintainer's approval", next: "an approver decides", ...over },
  needsYou: [], actions: [], notes: { untrusted: true, items: [] }, cursor: "seq:27",
});
const snap = { roomId: "3kq7x2ma", phase: "Active", driver: "human:291847362183", driverEpoch: 3, dataClass: "internal",
  you: { principal: "human:291847362183", role: "owner", approver: true, driver: true, webUI: true } };
const mount = () => { const h = document.createElement("header"); return { h, strip: mountStrip(h) }; };
const input = (over: Partial<StripInput> = {}): StripInput =>
  ({ roomId: "3kq7x2ma", snap, phase: "Active", driver: snap.driver, summary: summary(), needs: 0, ...over });

describe("the run status line", () => {
  const state = (over: Partial<Summary["status"]>) => summary({ state: "running", ...over });
  it("leads the Now band, a polite status", () => {
    const { h, strip } = mount();
    strip.update(input({ summary: state({ run: { id: "r1", role: "implementer", startedAt: new Date(Date.now() - 4 * 60000).toISOString() } }), running: true }));
    const first = h.querySelector(".strip-band > .band-main")!.firstElementChild!;
    expect(h.querySelector<HTMLElement>(".strip-band")!.dataset.kind).toBe("running"); // the band takes the status's tone
    expect(first.className).toBe("run-status");
    expect(first.getAttribute("aria-live")).toBeNull(); // the ticking age is never announced
    expect(first.textContent).toBe(" Running — implementer, 4 min");
    const live = h.querySelector(".run-status-live")!;
    expect(live.getAttribute("role")).toBe("status");
    expect(live.getAttribute("aria-live")).toBe("polite");
    expect(live.textContent).toBe("Running — implementer");
    expect(first.querySelector(".run-status-icon svg.icon-dot")).not.toBeNull();
    expect((first as HTMLElement).dataset.kind).toBe("running");
    expect(first.querySelector(".run-status-icon")?.getAttribute("aria-hidden")).toBe("true");
  });
  it("announces a change of status, never the age's tick", () => {
    vi.useFakeTimers();
    try {
      vi.setSystemTime(new Date("2026-11-11T10:00:20Z"));
      const h = document.createElement("header");
      const strip = mountStrip(h, () => Date.now());
      const sum = state({ run: { id: "r1", role: "implementer", startedAt: "2026-11-11T10:00:00Z" } });
      strip.update(input({ summary: sum, running: true }));
      const live = h.querySelector(".run-status-live")!;
      const node = live.firstChild;
      expect(live.textContent).toBe("Running — implementer");
      expect(h.querySelector(".run-status")?.textContent).toBe(" Running — implementer, 20 s");
      vi.setSystemTime(new Date("2026-11-11T10:00:21Z"));
      strip.update(input({ summary: sum, running: true }));
      expect(h.querySelector(".run-status")?.textContent).toBe(" Running — implementer, 21 s");
      expect(live.textContent).toBe("Running — implementer");
      expect(live.firstChild).toBe(node); // untouched: nothing for a screen reader to read again
      strip.update(input({ summary: state({ state: "done", phase: "Done" }) }));
      expect(live.textContent).toBe("Done — merged");
    } finally { vi.useRealTimers(); }
  });
  it("links an approval wait to the card, and says another approver when the viewer cannot decide", () => {
    const { h, strip } = mount();
    let jumped = 0;
    strip.onApprovalsClick(() => { jumped++; });
    strip.update(input({ summary: state({}), approvals: { total: 1, mine: 1 } }));
    const a = h.querySelector(".run-status a") as HTMLAnchorElement;
    expect(a.textContent).toBe("Waiting for you — approve a pending action");
    a.click();
    expect(jumped).toBe(1);
    strip.update(input({ summary: state({}), approvals: { total: 2, mine: 0 } }));
    expect(h.querySelector(".run-status")?.textContent).toBe(" Waiting for another approver");
  });
  it("links the PR to review, only on github.com", () => {
    const { h, strip } = mount();
    const sum = { ...state({ phase: "AwaitingHuman", state: "waiting_for_human", pr: { number: 42, url: "https://github.com/o/r/pull/42" } }),
      step: { kind: "pr" as const, label: "review and merge or close PR #42", url: "https://github.com/o/r/pull/42" } };
    strip.update(input({ summary: sum }));
    const a = h.querySelector(".run-status a") as HTMLAnchorElement;
    expect(a.textContent).toBe("Waiting — review and merge PR #42");
    expect(a.href).toBe("https://github.com/o/r/pull/42");
    strip.update(input({ summary: { ...sum, step: { ...sum.step, url: "https://evil.example/x" } } }));
    expect(h.querySelector(".run-status a")).toBeNull();
  });
  it("reads done, failed and stopped, and a sealed room without a summary", () => {
    const { h, strip } = mount();
    const text = () => h.querySelector(".run-status")?.textContent;
    strip.update(input({ summary: state({ state: "done", phase: "Done" }) }));
    expect(text()).toBe(" Done — merged");
    strip.update(input({ summary: state({ state: "failed", phase: "Rejected", reasonCode: "budget-task" }) }));
    expect(text()).toBe(" Failed — too little task budget left for a run"); // the code, not the prose reason
    strip.update(input({ summary: state({ state: "failed", phase: "Rejected", reasonCode: "ci_red" }) }));
    expect(text()).toBe(" Failed — CI stayed red");
    strip.update(input({ summary: state({ state: "waiting_for_human", phase: "Escalated", reason: "budget-task" }) }));
    expect(text()).toBe(" Escalated — a maintainer decides"); // an escalated task says so; a prose reason never enters the words
    strip.update(input({ summary: undefined, sealed: true }));
    expect(text()).toBe(" Stopped");
  });
  it("hides when nothing is known, and does not show agent text", () => {
    const { h, strip } = mount();
    strip.update(input({ summary: undefined }));
    expect((h.querySelector(".run-status") as HTMLElement).hidden).toBe(true);
    strip.update(input({ summary: state({ state: "waiting_for_human", phase: "Escalated", reason: "<img src=x onerror=alert(1)>" }) }));
    expect(h.querySelector(".run-status")?.textContent).toBe(" Escalated — a maintainer decides");
    expect(h.querySelector(".run-status img")).toBeNull();
  });
});

describe("the title strip", () => {
  it("prints the Now line with a relative time and links to the row", () => {
    const { h, strip } = mount();
    let clicked = 0;
    strip.onNowClick((seq) => { clicked = seq; });
    strip.update({ roomId: "3kq7x2ma", snap, phase: "Active", driver: snap.driver, needs: 0,
      now: { seq: 27, text: "terminal git log --oneline -3", status: "running", ts: new Date(Date.now() - 12_000).toISOString() } });
    expect(h.querySelector(".now")?.textContent).toBe("terminal git log --oneline -3 · running · just now");
    expect([...h.querySelectorAll(".now-link > span")].map((e) => [e.className, e.textContent]))
      .toEqual([["now-text now-text-call", "terminal git log --oneline -3"], ["now-meta", " · running · just now"]]);
    (h.querySelector(".now button") as HTMLButtonElement).click();
    expect(clicked).toBe(27);
  });
  it("says there is no run when nothing is running", () => {
    const { h, strip } = mount();
    strip.update({ roomId: "3kq7x2ma", snap, phase: "Open", driver: snap.driver, needs: 0 });
    expect(h.querySelector(".now")?.textContent).toBe("No run yet");
  });
  it("hints at Run only to an owner or the driver", () => {
    const { h, strip } = mount();
    strip.update(input({ summary: undefined }));
    expect(h.querySelector(".now-hint")?.textContent).toBe("Start one under Session › Run");
    strip.update(input({ summary: undefined, snap: { ...snap, you: { ...snap.you, role: "collaborator", driver: false } } }));
    expect(h.querySelector(".now-hint")).toBeNull();
  });
  it("hints at Run in no room whose task ended or that is sealed", () => {
    const { h, strip } = mount();
    strip.update(input({ summary: summary({ run: null, reason: undefined, next: undefined, state: "stopped", phase: "Stopped" }) }));
    expect(h.querySelector(".now-hint")).toBeNull();
    strip.update(input({ summary: undefined, sealed: true }));
    expect(h.querySelector(".now-hint")).toBeNull();
  });
  // The room already says what comes next (a /factory retry, a PR to merge): a second, other
  // way forward would contradict it.
  it("hints at Run only when the room does not already say what comes next", () => {
    const { h, strip } = mount();
    strip.update(input({ summary: summary({ run: undefined, reason: undefined }) }));
    expect(h.querySelector(".now-hint")).toBeNull();
    strip.update(input({ summary: { ...summary({ run: undefined, reason: undefined, next: undefined }), step: { kind: "pr", label: "merge PR #77" } } }));
    expect(h.querySelector(".now-hint")).toBeNull();
    strip.update(input({ summary: summary({ run: undefined, reason: undefined, next: undefined }) }));
    expect(h.querySelector(".now-hint")?.textContent).toBe("Start one under Session › Run");
    // An approval step is the Needs-you card's, not NEXT's: it tells no way forward here.
    strip.update(input({ summary: { ...summary({ run: undefined, reason: undefined, next: undefined }), step: { kind: "approve", label: "approve here" } } }));
    expect(h.querySelector(".now-hint")?.textContent).toBe("Start one under Session › Run");
  });
  it("re-renders the Now line's age on the same input as the clock moves", () => {
    let t = Date.parse("2026-10-04T14:00:00Z");
    const h = document.createElement("header");
    const strip = mountStrip(h, () => t);
    const i = input({ now: { seq: 3, text: "hi", status: "message", ts: "2026-10-04T13:59:58Z" } });
    strip.update(i);
    expect(h.querySelector(".now")?.textContent).toBe("hi · just now");
    t += 4 * 60_000;
    strip.update(i);
    expect(h.querySelector(".now")?.textContent).toBe("hi · 4 min ago");
    t += 2 * 3600_000;
    strip.update(i);
    expect(h.querySelector(".now")?.textContent).toBe("hi · 2 h ago");
  });
  // The 1 s refresh must not rebuild the strip: a focused PR link or Now button keeps its node.
  it("moves both ages in place, keeping every node", () => {
    let t = Date.parse("2026-10-04T14:04:30Z");
    const h = document.createElement("header");
    const strip = mountStrip(h, () => t);
    const i = input({ now: { seq: 3, text: "hi", status: "running", ts: "2026-10-04T14:04:28Z" } });
    strip.update(i);
    const [h1, link, btn] = [h.querySelector("h1"), h.querySelector("a"), h.querySelector(".now-link")];
    t += 60_000;
    strip.update(i);
    expect(h.querySelector(".chip-run")?.textContent).toBe("implementer · 5 min");
    expect(h.querySelector(".now")?.textContent).toBe("hi · running · 1 min ago");
    expect(h.querySelector("h1")).toBe(h1);
    expect(h.querySelector("a")).toBe(link);
    expect(h.querySelector(".now-link")).toBe(btn);
  });
  it("puts untrusted Now text in as text", () => {
    const { h, strip } = mount();
    strip.update(input({ now: { seq: 1, text: "<img src=x onerror=alert(1)>", status: "message", ts: new Date().toISOString() } }));
    expect(h.querySelector("img")).toBeNull();
    expect(h.querySelector(".now")?.textContent).toContain("<img src=x onerror=alert(1)>");
  });
  it("heads the page with the issue title and sets the tab title", () => {
    const { h, strip } = mount();
    strip.update({ roomId: "3kq7x2ma", snap, phase: "Active", driver: snap.driver, summary: summary(), needs: 0 });
    expect(h.querySelector("h1")?.textContent).toBe("#74 Chat view: pair tool calls");
    expect(document.title).toBe("#74 Chat view: pair tool calls · Implementing · Maku");
  });
  it("keeps the product name when there is no phase", () => {
    const { strip } = mount();
    strip.update({ roomId: "3kq7x2ma", phase: "", driver: "", needs: 0 });
    expect(document.title).toBe("Room 3kq7x2ma · Maku");
  });
  it("falls back to the room id before the summary arrives", () => {
    const { h, strip } = mount();
    strip.update({ roomId: "3kq7x2ma", snap, phase: "Open", driver: snap.driver, needs: 0 });
    expect(h.querySelector("h1")?.textContent).toBe("Room 3kq7x2ma");
  });
  // The connection is the dock's and the banner's: the strip repeated it.
  it("leaves the connection out of the strip", () => {
    const { h, strip } = mount();
    strip.update(input());
    expect(h.querySelector(".strip-conn")).toBeNull();
    expect(h.textContent).not.toMatch(/\blive\b/);
  });
  it("says the budget in the band as a labelled meter, what a spent one does in words, and the driver as 'you'", () => {
    const { h, strip } = mount();
    strip.update({ roomId: "3kq7x2ma", snap, phase: "Active", driver: snap.driver, summary: summary(), needs: 0 });
    const budget = h.querySelector<HTMLElement>(".strip-band .band-facts .chip-budget")!;
    expect(budget.textContent).toBe("Budget 189 k of 1.5 M tokens  13 % · stops when spent");
    expect(budget.title).toBe(""); // the words are on the page, not in a tooltip
    expect(budget.dataset.level).toBeUndefined();
    // CSP: no style= in markup; the fill is set through the CSSOM, which the CSP permits
    // (jsdom, like a browser, reflects it into the attribute, so the attribute is no evidence).
    expect((h.querySelector(".meter-bar") as HTMLElement).style.getPropertyValue("--fill")).toBe("13%");
    expect(h.querySelector(".chip-driver")?.textContent).toBe("Driven by you");
  });
  it("warns from 80 % of the budget, and past it", () => {
    const level = (used: number) => {
      const { h, strip } = mount();
      strip.update(input({ summary: summary({ budget: { usedTokens: used, limitTokens: 1000 } }) }));
      return h.querySelector<HTMLElement>(".chip-budget")!.dataset.level;
    };
    expect(level(799)).toBeUndefined();
    expect(level(800)).toBe("warn");
    expect(level(1000)).toBe("over");
  });
  // The status line already says where the task stands; a phase chip beside it said it again.
  it("drops the phase chip under a status line, the raw phase its tooltip", () => {
    const { h, strip } = mount();
    strip.update(input({ summary: summary({ phase: "Escalated", reason: undefined, next: undefined }) }));
    expect(h.querySelector(".run-status")?.textContent).toBe(" Escalated — a maintainer decides");
    expect(h.querySelector(".run-status")?.getAttribute("title")).toBe("phase: Escalated · room: Active");
    expect(h.querySelector(".chip-phase")).toBeNull();
  });
  it("leads with what comes next, who acts and what, then why", () => {
    const { h, strip } = mount();
    strip.update({ roomId: "3kq7x2ma", snap, phase: "Active", driver: snap.driver, summary: summary(), needs: 0 });
    const w = h.querySelector(".waiting")!;
    expect([...w.children].map((c) => [c.className, c.textContent])).toEqual([["next-what", "An approver decides"], ["next-why", "Why: the policy needs a maintainer's approval"]]);
    strip.update({ roomId: "3kq7x2ma", snap, phase: "Active", driver: snap.driver, summary: summary({ next: undefined }), needs: 0 });
    expect(h.querySelector(".waiting")?.textContent).toBe("The policy needs a maintainer's approval"); // a reason alone leads
    strip.update({ roomId: "3kq7x2ma", snap, phase: "Active", driver: snap.driver, summary: summary({ reason: undefined, next: undefined }), needs: 0 });
    expect(h.querySelector(".waiting")).toBeNull();
  });
  // One home per fact: what comes next is the band's, under the status, with no label of its own;
  // a closed room says so in the same place.
  it("keeps what comes next in the band, under the status, and a closed room's line there too", () => {
    const { h, strip } = mount();
    strip.update(input({ running: false }));
    expect(h.querySelector(".strip-band > .strip-tail.strip-next .waiting")).not.toBeNull();
    expect(h.querySelector(".next-label")).toBeNull();
    strip.update(input({ sealed: true, summary: summary({ phase: "Closed", reason: undefined, next: undefined }) }));
    expect(h.querySelector(".strip-band > .strip-tail > .closed")).not.toBeNull();
    expect(h.querySelector(".strip-next")).toBeNull();
  });
  // D5: NEXT says only what the room waits on; what Needs you holds, the pill takes you to.
  describe("NEXT", () => {
    const yourMove = (h: HTMLElement) => [...h.querySelectorAll(".strip-next .waiting")].map((d) => d.textContent);
    it("suppresses the NEXT box while approvals or Needs-you cards already hold the action", () => {
      const { h, strip } = mount();
      strip.update(input({ approvals: { total: 2, mine: 2 }, needs: 2, summary: { ...summary(), step: { kind: "approve", label: "approve here" } } }));
      expect(yourMove(h)).toEqual([]);
      expect(h.querySelector(".strip-next")).toBeNull();
      expect(h.querySelector(".next-label")).toBeNull();
      expect(h.querySelector(".approvals-banner")).toBeNull();
      // Even when the viewer cannot decide (needs: 0), pending approvals still suppress duplicate NEXT copy.
      strip.update(input({ approvals: { total: 1, mine: 0 }, needs: 0, summary: summary() }));
      expect(h.querySelector(".strip-next")).toBeNull();
    });
    it("keeps a step that is no Needs-you item when needs is zero, and drops NEXT once Needs you holds it", () => {
      const { h, strip } = mount();
      const step = { kind: "pr" as const, label: "review and merge or close PR #77", url: "https://github.com/o/r/pull/77" };
      strip.update(input({ summary: { ...summary(), step } }));
      expect(yourMove(h)).toEqual(["An approver decidesWhy: the policy needs a maintainer's approval", "Your move: review and merge or close PR #77"]);
      const merge = { kind: "merge" as const, id: "77", what: "merge it", url: step.url };
      // Still drops a step already listed in summary.needsYou even when needs is 0.
      strip.update(input({ needs: 0, summary: { ...summary(), step, needsYou: [merge] } }));
      expect(yourMove(h)).toEqual(["An approver decidesWhy: the policy needs a maintainer's approval"]);
      // Once Needs-you holds the card (needs > 0), the NEXT box is suppressed altogether.
      strip.update(input({ needs: 1, summary: { ...summary(), step, needsYou: [merge] } }));
      expect(h.querySelector(".strip-next")).toBeNull();
      const answer = { kind: "answer" as const, label: "answer the question on issue #3", url: "https://github.com/o/r/issues/3" };
      const question = { kind: "question" as const, id: "3", what: "a question", url: answer.url };
      strip.update(input({ needs: 0, summary: { ...summary(), step: answer, needsYou: [question] } }));
      expect(yourMove(h)).toEqual(["An approver decidesWhy: the policy needs a maintainer's approval"]);
    });
    it("is absent with nothing to say", () => {
      const { h, strip } = mount();
      strip.update(input({ approvals: { total: 1, mine: 1 }, needs: 1,
        summary: { ...summary({ reason: undefined, next: undefined }), step: { kind: "approve", label: "approve here" } } }));
      expect(h.querySelector(".strip-next")).toBeNull();
      expect(h.querySelector(".next-label")).toBeNull();
    });
  });
  it("sets a backticked command as code with a copy button that announces and resets after 2s, and the rest as text", async () => {
    vi.useFakeTimers();
    const { h, strip } = mount();
    let copied = "";
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: (t: string) => { copied = t; return Promise.resolve(); } } });
    try {
      strip.update(input({ summary: summary({ reason: "the agent stopped on an error",
        next: "a maintainer comments `/factory retry` on the issue, or `<img src=x>`" }) }));
      const line = h.querySelector(".waiting")!;
      expect([...line.querySelectorAll("code")].map((c) => c.textContent)).toEqual(["/factory retry", "<img src=x>"]);
      expect(line.querySelector("img")).toBeNull();
      const copy = line.querySelector<HTMLButtonElement>("button.copy-code")!;
      const live = line.querySelector<HTMLElement>(".copy-live")!;
      expect(live.getAttribute("role")).toBe("status");
      expect(live.getAttribute("aria-live")).toBe("polite");
      expect(copy.getAttribute("aria-label")).toBe("Copy /factory retry");
      copy.click();
      await vi.advanceTimersByTimeAsync(0);
      expect(copied).toBe("/factory retry");
      expect(copy.textContent).toBe("Copied");
      expect(live.textContent).toBe("Copied /factory retry");
      await vi.advanceTimersByTimeAsync(1999);
      expect(copy.textContent).toBe("Copied");
      await vi.advanceTimersByTimeAsync(1);
      expect(copy.textContent).toBe("Copy");
      expect(live.textContent).toBe("");
    } finally {
      Reflect.deleteProperty(navigator, "clipboard");
      vi.useRealTimers();
    }
  });
  it("names a step no Needs-you card holds, and links the PR for a room held on GitHub", () => {
    const { h, strip } = mount();
    const step = { kind: "pr" as const, label: "review and merge or close PR #77", url: "https://github.com/o/r/pull/77" };
    strip.update({ roomId: "3kq7x2ma", snap, phase: "Active", driver: snap.driver, summary: { ...summary(), step }, needs: 0 });
    const line = [...h.querySelectorAll(".waiting")].find((d) => d.textContent?.startsWith("Your move"))!;
    expect(line.textContent).toBe("Your move: review and merge or close PR #77");
    expect(line.querySelector("a")?.getAttribute("href")).toBe(step.url);
    // An off-GitHub URL is not linked, only said.
    strip.update({ roomId: "3kq7x2ma", snap, phase: "Active", driver: snap.driver, needs: 0,
      summary: { ...summary(), step: { kind: "answer", label: "answer the question on issue #3", url: "https://evil.example/x" } } });
    const bad = [...h.querySelectorAll(".waiting")].find((d) => d.textContent?.startsWith("Your move"))!;
    expect(bad.querySelector("a")).toBeNull();
    expect(bad.textContent).toBe("Your move: answer the question on issue #3");
  });
  it("shows a needs-you pill only when something does, and a closed line when sealed", () => {
    const { h, strip } = mount();
    strip.update({ roomId: "3kq7x2ma", snap, phase: "Active", driver: snap.driver, summary: summary(), needs: 2 });
    expect(h.querySelector(".needs-pill")?.textContent).toBe("Needs you · 2");
    strip.update({ roomId: "3kq7x2ma", snap, phase: "Closed", driver: snap.driver, summary: summary(), needs: 0,
      sealedBy: { who: "human:291847362183", at: "2026-10-04T14:05:00Z" } });
    expect(h.querySelector(".needs-pill")).toBeNull();
    expect(h.querySelector(".closed")?.textContent).toMatch(/^Closed .* by you$/);
  });

  // Moved from the summary's status block: the parts the strip took over.
  it("calls the pill's handler on click", () => {
    const { h, strip } = mount();
    let clicked = 0;
    strip.onNeedsClick(() => clicked++);
    strip.update(input({ needs: 1 }));
    h.querySelector<HTMLButtonElement>(".needs-pill")!.click();
    expect(clicked).toBe(1);
  });
  it("shows the room phase as a chip when no status line says more", () => {
    const { h, strip } = mount();
    strip.update(input({ summary: undefined }));
    expect(h.querySelector<HTMLElement>(".run-status")!.hidden).toBe(true);
    expect(h.querySelector(".chip-phase")?.textContent).toBe("Active");
    strip.update(input({ summary: summary({ phase: "Escalated" }) }));
    expect(h.querySelector(".chip-phase")).toBeNull();
  });
  it("names the run, its role and how long it has run", () => {
    const h = document.createElement("header");
    const strip = mountStrip(h, () => Date.parse("2026-10-04T14:04:30Z"));
    strip.update(input());
    expect(h.querySelector(".strip-tier1 .chip-run")?.textContent).toBe("implementer · 4 min");
    expect(h.querySelector(".strip-tier2 .chip-run-detail")?.textContent).toBe("ikely2yk");
  });
  it("names the run's model (its claim's) and effort (its harness's)", () => {
    const at = () => Date.parse("2026-10-04T14:12:30Z");
    const chipFor = (over: Partial<Summary["status"]>) => {
      const h = document.createElement("header");
      mountStrip(h, at).update(input({ summary: summary(over) }));
      return h.querySelector(".chip-run-detail")?.textContent;
    };
    expect(chipFor({ runModel: { run: "ikely2yk", model: "agent-default", effort: "high" } })).toBe("ikely2yk · agent-default · high");
    // The last run's, when the facts' run is that one (the agent left, the chip still shows).
    expect(chipFor({ lastRunModel: { run: "ikely2yk", model: "agent-default", effort: "low" } })).toBe("ikely2yk · agent-default · low");
    expect(chipFor({ runModel: { run: "ikely2yk", effort: "max" } })).toBe("ikely2yk · max");
    // Another run's model is not this run's; with neither known the chip is as before.
    expect(chipFor({ runModel: { run: "zzzzzzzz", model: "agent-default", effort: "high" } })).toBe("ikely2yk");
    expect(chipFor({})).toBe("ikely2yk");
  });
  it("keeps the model and effort when the run's age moves in place", () => {
    let t = Date.parse("2026-10-04T14:04:30Z");
    const h = document.createElement("header");
    const strip = mountStrip(h, () => t);
    const i = input({ summary: summary({ runModel: { run: "ikely2yk", model: "agent-default", effort: "high" } }) });
    strip.update(i);
    const [chip, detail] = [h.querySelector(".chip-run"), h.querySelector(".chip-run-detail")];
    t += 60_000;
    strip.update(i);
    expect(h.querySelector(".chip-run")).toBe(chip);
    expect(h.querySelector(".chip-run-detail")).toBe(detail);
    expect(chip?.textContent).toBe("implementer · 5 min");
    expect(detail?.textContent).toBe("ikely2yk · agent-default · high");
  });
  it("leads the run chip with its role and age, the id, model and effort receding in the details", () => {
    const { h, strip } = mount();
    strip.update(input({ summary: summary({ runModel: { run: "ikely2yk", model: "agent-default", effort: "high" } }) }));
    const parts = (sel: string) => [...h.querySelectorAll(`${sel} > :not(.sep)`)].map((e) => [e.className, e.textContent]);
    expect(parts(".chip-run-detail")).toEqual([["run-id", "ikely2yk"], ["run-model", "agent-default"], ["run-model", "high"]]);
    expect(parts(".chip-run").map((p) => p[0])).toEqual(["run-role", "dur run-age"]);
    const age = h.querySelector<HTMLTimeElement>(".chip-run time.run-age")!;
    expect(age.dateTime).toBe(new Date(age.dateTime).toISOString());
    expect(age.title).toBe(new Date(age.dateTime).toLocaleString());
  });
  // D1: tier 1 is what a glance needs; tier 2 the rest, folded behind Details on a phone.
  it("puts the phase and the persona and run's age in tier 1, in that order, and Needs you in the band", () => {
    const { h, strip } = mount();
    strip.update(input({ summary: summary({ phase: "" }), needs: 2 }));
    const tier1 = h.querySelector(".strip-chips > .strip-tier1")!;
    expect([...tier1.children].map((c) => c.classList[c.classList.length - 1])).toEqual(["chip-phase", "chip-run"]);
    expect(h.querySelector(".strip-band .band-acts > .needs-pill")?.textContent).toBe("Needs you · 2");
    expect([...tier1.querySelectorAll(".chip-run > :not(.sep)")].map((c) => c.className)).toEqual(["run-role", "dur run-age"]);
    expect(tier1.querySelector("time.run-age")).not.toBeNull();
  });
  it("folds the rest into a closed Details disclosure, which keeps its state across a rebuild", () => {
    const { h, strip } = mount();
    strip.update(input());
    const d = h.querySelector<HTMLDetailsElement>(".strip-chips > details.strip-details")!;
    expect(d.open).toBe(false);
    expect(d.querySelector(":scope > summary")?.textContent).toBe("Details");
    expect(d.querySelector(":scope > .strip-tier2")).not.toBeNull();
    d.open = true;
    strip.update(input({ summary: summary({ budget: { usedTokens: 1, limitTokens: 10 } }) }));
    expect(h.querySelector("details.strip-details")).toBe(d);
    expect(d.open).toBe(true);
  });
  // Tier 2 opens by matchMedia, not by ::details-content: every browser shows it on a desktop.
  describe("Details by width", () => {
    const WIDE = "(min-width: 641px)";
    type Listener = () => void;
    const media = (wide: boolean) => {
      const listeners = new Set<Listener>();
      const mq = { matches: wide, media: WIDE,
        addEventListener: (_: string, f: Listener) => { listeners.add(f); },
        removeEventListener: (_: string, f: Listener) => { listeners.delete(f); } };
      vi.stubGlobal("matchMedia", (q: string) => { expect(q).toBe(WIDE); return mq; });
      return { listeners, set(w: boolean) { mq.matches = w; for (const f of [...listeners]) f(); } };
    };
    afterEach(() => { vi.unstubAllGlobals(); });
    const details = (h: HTMLElement) => h.querySelector<HTMLDetailsElement>("details.strip-details")!;

    it("opens on a desktop", () => {
      media(true);
      const { h, strip } = mount();
      strip.update(input());
      expect(details(h).open).toBe(true);
    });
    it("stays closed on a phone, and keeps the reader's choice across a rebuild", () => {
      media(false);
      const { h, strip } = mount();
      strip.update(input());
      expect(details(h).open).toBe(false);
      details(h).open = true;
      strip.update(input({ summary: summary({ budget: { usedTokens: 1, limitTokens: 10 } }) }));
      expect(details(h).open).toBe(true);
    });
    it("follows the width as it changes, and drops its listener when disposed", () => {
      const m = media(false);
      const { h, strip } = mount();
      strip.update(input());
      m.set(true);
      expect(details(h).open).toBe(true);
      m.set(false);
      expect(details(h).open).toBe(false);
      expect(m.listeners.size).toBe(1);
      strip.dispose();
      expect(m.listeners.size).toBe(0);
    });
  });
  it("has no Details when there is nothing to fold", () => {
    const { h, strip } = mount();
    strip.update({ roomId: "3kq7x2ma", phase: "", driver: "", needs: 0 });
    expect(h.querySelector("details.strip-details")).toBeNull();
  });
  it("clusters tier 2's facts: the run, its links, who may reach it; the cost is the band's", () => {
    const { h, strip } = mount();
    strip.update(input({ dashboards: [{ label: "Room", url: "https://g.example.com/?r={room}" }],
      summary: summary({ lastVerdict: { by: "reviewer", verdict: "approved", at: "2026-10-04T13:00:00Z" } }) }));
    const groups = [...h.querySelectorAll<HTMLElement>(".strip-tier2 > .fact-group")].map((g) => [g.dataset.group, [...g.children].map((c) => c.classList[1])]);
    expect(groups).toEqual([["run", ["chip-run-detail", "chip-verdict"]], ["links", ["chip-pr", "chip-dashboards"]], ["who", ["chip-class", "chip-driver"]]]);
    expect([...h.querySelectorAll(".strip-chips .fact-label")].map((l) => l.textContent)).toEqual(["Dashboards:", "Data:", "Driven by"]);
  });
  it("puts a run's model in as text", () => {
    const { h, strip } = mount();
    const evil = "<img src=x onerror=alert(1)>";
    strip.update(input({ summary: summary({ runModel: { run: "ikely2yk", model: evil, effort: evil } }) }));
    expect(h.querySelector("img")).toBeNull();
    expect(h.querySelector(".chip-run-detail")?.textContent).toContain(evil);
  });
  it("names another driver short, the full id and what a driver does as a title", () => {
    const { h, strip } = mount();
    strip.update(input({ driver: "human:999999999999" }));
    const d = h.querySelector(".chip-driver")!;
    expect(d.textContent).toBe("Driven by human:9999…");
    expect(d.getAttribute("title")).toBe("human:999999999999: the one who may steer or interrupt the running run");
    strip.update(input({ driver: "system:factory" }));
    expect(h.querySelector(".chip-driver")?.textContent).toBe("Driven by the factory");
  });
  it("says the data class with what it allows", () => {
    const { h, strip } = mount();
    strip.update(input());
    const c = h.querySelector<HTMLElement>(".chip-class")!;
    expect(c.textContent).toBe("Data: internal");
    expect(c.title).toBe("Internal: the runs use self-hosted models only, with no egress");
    strip.update(input({ snap: { ...snap, dataClass: "public" } }));
    expect(h.querySelector<HTMLElement>(".chip-class")!.title).toBe("Public: the runs may use external model providers");
  });
  // Your role shows only when it stops you: an owner, a collaborator or an approver can act.
  it("says View only to a watcher who cannot approve, and nothing to anyone who can act", () => {
    const you = (role: string, approver: boolean) => {
      const { h, strip } = mount();
      strip.update(input({ snap: { ...snap, you: { ...snap.you, role, approver, driver: false } } }));
      return h.querySelector(".chip-you")?.textContent;
    };
    expect(you("watcher", false)).toBe("View only");
    expect(you("watcher", true)).toBeUndefined();
    expect(you("collaborator", false)).toBeUndefined();
    expect(you("owner", true)).toBeUndefined();
  });
  it("links the title to its issue, and drops the issue chip", () => {
    const { h, strip } = mount();
    strip.update(input());
    const a = h.querySelector("h1 a")!;
    expect(a.getAttribute("href")).toBe("https://github.com/o/r/issues/74");
    expect(a.textContent).toBe("#74 Chat view: pair tool calls");
    expect(h.querySelector(".chip-issue")).toBeNull();
    strip.update(input({ summary: summary({ issue: { number: 3, url: "https://github.com/o/r/issues/3" } }) }));
    expect(h.querySelector("h1")?.textContent).toBe("Room 3kq7x2ma");
    expect(h.querySelector(".chip-issue a")?.textContent).toBe("Issue #3");
  });
  it("renders untrusted text as text, never as markup", () => {
    const { h, strip } = mount();
    const evil = "<img src=x onerror=alert(1)>";
    strip.update(input({ summary: summary({ reason: evil, next: evil, issue: { number: 1, url: "https://x.example/1", title: evil },
      run: { id: evil, role: evil } }) }));
    expect(h.querySelector("img")).toBeNull();
    expect(h.querySelector("h1")?.textContent).toBe(`#1 ${evil}`);
  });
  it("links only https URLs", () => {
    const { h, strip } = mount();
    strip.update(input({ summary: summary({ pr: { number: 7, url: "javascript:alert(1)" }, issue: { number: 3, url: "http://insecure.example/3" } }) }));
    const hrefs = [...h.querySelectorAll("a")].map((a) => a.getAttribute("href"));
    expect(hrefs.some((x) => x?.startsWith("javascript:") || x?.startsWith("http:"))).toBe(false);
    expect(h.textContent).toContain("javascript:alert(1)");
    expect(h.querySelector("h1 a")).toBeNull();
    strip.update(input());
    expect([...h.querySelectorAll("a")].map((a) => a.getAttribute("href")))
      .toEqual(["https://github.com/o/r", "https://github.com/o/r/issues/74", "https://github.com/o/r/issues/74", "https://github.com/o/r/pull/77"]);
  });
  it("skips the parts the broker omits", () => {
    const { h, strip } = mount();
    strip.update(input({ summary: summary({ run: { id: "run-1", role: "implementer" }, budget: null, pr: null,
      issue: { number: 3, url: "https://github.com/o/r/issues/3" }, reason: undefined, next: undefined }) }));
    expect(h.querySelector(".chip-run")?.textContent).toBe("implementer");
    expect(h.querySelector(".chip-run-detail")?.textContent).toBe("run-1");
    expect(h.querySelector(".chip-budget")).toBeNull();
    expect(h.querySelector("h1")?.textContent).toBe("Room 3kq7x2ma");
    expect(h.textContent).not.toMatch(/undefined|null|NaN/);
  });
  it("renders before the state frame, from the room id alone", () => {
    const { h, strip } = mount();
    strip.update({ roomId: "3kq7x2ma", phase: "", driver: "", needs: 0 });
    expect(h.querySelector("h1")?.textContent).toBe("Room 3kq7x2ma");
    expect(h.textContent).not.toMatch(/undefined|driver:/);
  });

  // gcp-0, 2026-11-25: the plan card's buttons are the move; Next does not repeat them as commands.
  it("folds the plan's slash commands under one line when a card offers the acts", () => {
    const next = "comment `/factory plan approve`, `/factory plan revise <comment>`, or `/factory plan split`";
    const st = (over: object) => { const b = summary(); return { ...b, status: { ...b.status, reason: "waiting on plan approval", next, reasonCode: "plan_review", ...over } }; };
    const { h, strip } = mount();
    strip.update(input({ summary: st({}), cardActs: ["plan"] }));
    const line = h.querySelector(".strip-next .waiting")!;
    expect(line.firstChild?.textContent).toBe("Approve, revise or split the plan on its card under Needs you");
    expect(line.querySelector(".next-why")?.textContent).toBe("Why: waiting on plan approval");
    const fold = line.querySelector<HTMLDetailsElement>("details.next-commands")!;
    expect(fold.open).toBe(false);
    expect(fold.querySelector("summary")?.textContent).toBe("or comment on the issue");
    expect([...fold.querySelectorAll("code")].map((c) => c.textContent)).toEqual(["/factory plan approve", "/factory plan revise <comment>", "/factory plan split"]);
    // Without the card's controls (a watcher, the act off), the commands are the way forward.
    strip.update(input({ summary: st({}), cardActs: [] }));
    expect(h.querySelector("details.next-commands")).toBeNull();
    expect(h.querySelectorAll(".strip-next .waiting code").length).toBe(3);
  });

  // Q2: after a run ends the page says so, and the Now line names the last activity.
  describe("with no agent present", () => {
    const hi = { seq: 3, text: "hi", status: "ok" as const, ts: "2026-10-04T13:59:58Z" };
    const at = () => Date.parse("2026-10-04T14:00:00Z");
    it.each([
      ["a room that never ran, a human's message aside", { ran: false, summary: summary({ run: null }), now: { ...hi, status: "message" as const } }, "No run yet"],
      ["a run that ended, with its last activity", { ran: true, now: hi }, "Last: hi · just now"],
      ["a run that ended with no activity seen", { ran: true, now: undefined }, "No run"],
    ])("%s", (_name, over, want) => {
      const h = document.createElement("header");
      const strip = mountStrip(h, at);
      // The room says nothing of what comes next: only then does the hint point at Run.
      const base = "summary" in over ? over.summary : summary();
      strip.update(input({ running: false, ...over, summary: { ...base, status: { ...base.status, next: undefined } } }));
      expect(h.querySelector(".now")?.textContent).toBe(want);
      expect(h.querySelector(".now-hint")?.textContent).toBe("Start one under Session › Run");
      expect(h.querySelector(".chip-run")).toBeNull(); // the facts' run is over: no ageing chip
      expect(h.querySelector(".chip-run-detail")).toBeNull();
    });
    it("says the plan waits for approval while a plan-first task is in plan review (gcp-0, 2026-11-25)", () => {
      const h = document.createElement("header");
      const strip = mountStrip(h, at);
      const base = summary();
      const handed = { ...hi, text: "Scope handed off to the implementer" };
      strip.update(input({ running: false, ran: true, now: handed, summary: { ...base, status: { ...base.status, reasonCode: "plan_review" } } }));
      expect(h.querySelector(".now")?.textContent).toBe("Last: The scoper proposed a plan; it waits for approval · just now");
      expect(h.querySelector(".now")?.textContent).not.toContain("handed off");
      strip.update(input({ running: false, ran: true, now: handed, summary: { ...base, status: { ...base.status, reasonCode: "plan_review" } } }));
      expect(h.querySelector(".now")?.textContent).not.toContain("handed off"); // the same input again: the tick keeps the words
      strip.update(input({ running: false, ran: true, now: handed, summary: { ...base, status: { ...base.status, reasonCode: "split_proposed" } } }));
      expect(h.querySelector(".now")?.textContent).toBe("Last: The scoper proposed a split; it waits for a decision · just now");
    });
    it("links the last activity to its row", () => {
      const h = document.createElement("header");
      const strip = mountStrip(h, at);
      let clicked = 0;
      strip.onNowClick((seq) => { clicked = seq; });
      strip.update(input({ running: false, ran: true, now: hi }));
      h.querySelector<HTMLButtonElement>(".now-link")!.click();
      expect(clicked).toBe(3);
    });
    it("names the run again once an agent joins", () => {
      const h = document.createElement("header");
      const strip = mountStrip(h, () => Date.parse("2026-10-04T14:04:30Z"));
      strip.update(input({ running: false, ran: true, now: hi }));
      strip.update(input({ running: true, ran: true, now: hi }));
      expect(h.querySelector(".now")?.textContent).toBe("hi · ok · 4 min ago");
      expect(h.querySelector(".chip-run")?.textContent).toBe("implementer · 4 min");
    });
  });
  it("shows the last verdict, as maku status does", () => {
    const { h, strip } = mount();
    strip.update(input({ summary: summary({ lastVerdict: { by: "reviewer", verdict: "changes_requested", at: "2026-10-04T13:00:00Z" } }) }));
    expect(h.querySelector(".chip-verdict")?.textContent).toBe("last verdict: reviewer changes_requested");
    strip.update(input());
    expect(h.querySelector(".chip-verdict")).toBeNull();
  });
  it("reads the breadcrumb and title, the Now band with what comes next, then the quiet facts", () => {
    const { h, strip } = mount();
    strip.update(input({ now: { seq: 1, text: "hi", status: "message", ts: new Date().toISOString() } }));
    const order = [...h.querySelector(".strip")!.children].map((c) => c.classList[0]);
    expect(order).toEqual(["strip-head", "strip-band", "strip-chips", "run-status-live"]);
    expect([...h.querySelector(".strip-head")!.children].map((c) => c.className)).toEqual(["strip-crumbs", "strip-title"]);
    // A run on: the status and what it does now lead; what comes next under them.
    expect([...h.querySelector(".strip-band")!.children].map((c) => c.classList[0])).toEqual(["band-main", "strip-tail", "band-facts"]);
    expect([...h.querySelector(".band-main")!.children].map((c) => c.className)).toEqual(["run-status", "band-quiet", "strip-now"]);
    expect(h.querySelector<HTMLElement>(".strip-band")!.dataset.run).toBe("on");
  });
  it("keeps the title, the chips and a focused pill in place when only the count moves", () => {
    const { h, strip } = mount();
    document.body.append(h);
    try {
      strip.update(input({ needs: 1 }));
      const [h1, pr, pill] = [h.querySelector("h1"), h.querySelector(".chip-pr"), h.querySelector<HTMLButtonElement>(".needs-pill")!];
      pill.focus();
      strip.update(input({ needs: 2 }));
      expect(h.querySelector("h1")).toBe(h1);
      expect(h.querySelector(".chip-pr")).toBe(pr);
      expect(h.querySelector(".needs-pill")).toBe(pill);
      expect(pill.textContent).toBe("Needs you · 2");
      expect(document.activeElement).toBe(pill);
      strip.update(input({ needs: 0 }));
      expect(h.querySelector(".needs-pill")).toBeNull();
      strip.update(input({ needs: 3 }));
      expect(h.querySelector(".needs-pill")?.textContent).toBe("Needs you · 3");
      expect(h.querySelector(".band-acts")!.firstElementChild?.className).toBe("needs-pill"); // before Stop
    } finally {
      h.remove();
    }
  });
  it.each([["Closed", "Closed"], ["Sealed", "Sealed"]])("says %s when sealed with no known closer", (phase, want) => {
    const { h, strip } = mount();
    strip.update(input({ sealed: true, summary: summary({ phase, reason: undefined, next: undefined }) }));
    expect(h.querySelector(".closed")?.textContent).toBe(want);
  });
  it("says Closed from the room phase alone when no summary says more", () => {
    const { h, strip } = mount();
    strip.update(input({ sealed: true, phase: "Closed", summary: undefined }));
    expect(h.querySelector(".closed")?.textContent).toBe("Closed");
    strip.update(input({ sealed: true, phase: "Active", summary: undefined }));
    expect(h.querySelector(".closed")?.textContent).toBe("Sealed");
  });
});

// One fixture for Go and TS: the broker's own golden summaries, read where internal/summary keeps them.
describe("the broker's golden summaries in the strip", () => {
  const dir = join(__dirname, "../../internal/summary/testdata");
  const files = readdirSync(dir).filter((f) => f.endsWith(".json"));
  it.each(files)("%s renders every part it carries", (f) => {
    const { want } = JSON.parse(readFileSync(join(dir, f), "utf8")) as { want: Summary };
    const { h, strip } = mount();
    strip.update(input({ summary: want }));
    const phase = h.querySelector(".chip-phase")?.textContent ?? h.querySelector(".run-status")?.getAttribute("title");
    expect(phase).toContain(want.status.phase);
    if (want.status.pr) expect(h.textContent).toContain(`#${want.status.pr.number}`);
    if (want.status.issue) expect(h.textContent).toContain(`#${want.status.issue.number}`);
    const told = [want.status.runModel, want.status.lastRunModel].find((m) => m && m.run === want.status.run?.id);
    if (told?.model) expect(h.querySelector(".chip-run-detail")?.textContent).toContain(` · ${told.model}`);
    expect(h.textContent).not.toMatch(/undefined|null|NaN|Invalid Date/);
  });
});

describe("the strip on a phone", () => {
  const css = readFileSync(join(__dirname, "../src/app.css"), "utf8");
  // Every @media (max-width: 640px) block, and the stylesheet without them: the desktop's.
  const phoneRe = /@media \(max-width: 640px\)\s*{([\s\S]*?)\n}\n/g;
  const phone = [...css.matchAll(phoneRe)].map((m) => m[1]).join("\n");
  const desktop = css.replace(phoneRe, "");
  const decl = (src: string, sel: string) => {
    const esc = sel.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
    const m = src.match(new RegExp(`(?:^|\\n)\\s*${esc}\\s*{([^}]*)}`));
    expect(m, `rule ${sel}`).not.toBeNull();
    return m![1];
  };
  const clamp2 = /display:\s*-webkit-box;[^}]*-webkit-line-clamp:\s*2;[^}]*-webkit-box-orient:\s*vertical;[^}]*overflow:\s*hidden/;

  it("keeps the full title in title=, for the line a phone clamps", () => {
    const { h, strip } = mount();
    strip.update(input());
    expect(h.querySelector(".strip-title")?.getAttribute("title")).toBe("#74 Chat view: pair tool calls");
    strip.update(input({ summary: undefined }));
    expect(h.querySelector(".strip-title")?.getAttribute("title")).toBe("Room 3kq7x2ma");
  });
  it("lets nothing in the strip scroll sideways: both tiers wrap", () => {
    expect(css).not.toMatch(/\.strip[^{]*{[^}]*(overflow-x:\s*auto|flex-wrap:\s*nowrap)/);
    for (const sel of [".strip-tier1", ".strip-tier2"]) expect(decl(desktop, sel), sel).toMatch(/flex-wrap:\s*wrap/);
    expect(decl(desktop, ".fact-group")).toMatch(/flex-wrap:\s*wrap/);
    expect(phone).not.toMatch(/\.fact-group\s*{[^}]*nowrap/);
  });
  it("hides the Details toggle above 640 px, and never hides it below", () => {
    const wide = [...css.matchAll(/@media \(min-width: 641px\)\s*{([\s\S]*?)\n}\n/g)].map((m) => m[1]).join("\n");
    expect(decl(wide, ".strip-details > summary")).toMatch(/display:\s*none/);
    expect(css).not.toMatch(/::details-content/); // matchMedia opens it: no browser-gated CSS
    expect(phone).not.toMatch(/strip-details[^{]*{[^}]*display:\s*none/);
  });
  // Needs you and Stop end the band's facts row at every desktop width; the facts wrap inside
  // their own box first. Only a phone lets the row itself wrap.
  it("ends the band's facts row with Needs you and Stop, wrapping the row only on a phone", () => {
    expect(decl(desktop, ".band-facts")).toMatch(/flex-wrap:\s*nowrap/);
    expect(decl(desktop, ".band-info")).toMatch(/flex-wrap:\s*wrap;[^}]*min-width:\s*0;[^}]*flex:\s*1 1 auto/);
    expect(decl(desktop, ".band-acts")).toMatch(/margin-left:\s*auto;\s*flex:\s*none/);
    expect(decl(phone, ".page-header .band-facts")).toMatch(/flex-wrap:\s*wrap/);
  });
  // The band spans the header under the nav, whatever it holds: the strip is a subgrid of the
  // header's middle and actions columns, its head alone kept beside the nav.
  it("spans the band across the header's column under the nav, at every state", () => {
    const wide = [...css.matchAll(/@media \(min-width: 641px\)\s*{([\s\S]*?)\n}\n/g)].map((m) => m[1]).join("\n");
    expect(decl(wide, ".page-header > .strip")).toMatch(/grid-column:\s*2 \/ -1;[^}]*grid-template-columns:\s*subgrid/);
    expect(decl(wide, ".page-header > .strip > *")).toMatch(/grid-column:\s*1 \/ -1/);
    expect(decl(wide, ".page-header > .strip > .strip-head")).toMatch(/grid-column:\s*1;/);
    expect(decl(wide, ".page-header:has(> .strip) > .header-actions")).toMatch(/grid-column:\s*3;\s*grid-row:\s*1/);
  });
  it("gives the Details toggle a full target on a phone", () => {
    expect(decl(phone, ".strip-details > summary")).toMatch(/padding-block:\s*12px;[^}]*margin-block:\s*-12px/);
  });
  it("clamps the title, what comes next, its why and the Now line to two lines each", () => {
    for (const sel of [".strip-title", ".page-header .next-what, .page-header .next-why", ".page-header .now-link"]) expect(decl(phone, sel), sel).toMatch(clamp2);
  });
  it("leaves the desktop strip as it was", () => {
    expect(desktop).not.toMatch(/line-clamp|scrollbar-width/);
    expect(decl(desktop, ".strip-tier2")).toMatch(/flex-wrap:\s*wrap/);
  });
});

describe("formatting", () => {
  // The same boundaries as maku's tokens() (internal/maku TestBudgetTextBoundaries).
  it.each([[0, "0"], [999, "999"], [1000, "1 k"], [189093, "189 k"], [999_499, "999 k"], [999_500, "1 M"], [1_000_000, "1 M"],
    [1_500_000, "1.5 M"], [4000000, "4 M"]])("fmtTokens(%d) = %s", (n, s) => expect(fmtTokens(n)).toBe(s));
  it("reads a zero limit as no limit, with no percentage", () => {
    const { h, strip } = mount();
    strip.update(input({ summary: summary({ budget: { usedTokens: 5000, limitTokens: 0 } }) }));
    expect(h.querySelector(".chip-budget")?.textContent?.trim()).toBe("Budget 5 k tokens");
    expect(h.querySelector(".chip-budget .meter-bar")).toBeNull();
    expect(h.querySelector<HTMLElement>(".chip-budget")!.title).toBe("");
  });
  it("shortens a principal and keeps a short one", () => {
    expect(shortPrincipal("human:291847362183")).toBe("human:2918…");
    expect(shortPrincipal("system:factory")).toBe("system:factory");
  });
});

// Operator-configured dashboards (human.dashboards): one chip in tier 2's links; none
// configured, no element at all.
describe("the strip's dashboards", () => {
  const templates = [
    { label: "Room metrics", url: "https://grafana.example.com/d/agent-room/x?var-room={room}" },
    { label: "Run", url: "https://grafana.example.com/d/agent-run/x?var-run={run}" },
    { label: "Task", url: "https://grafana.example.com/d/agent-factory/x?var-task={task}" },
  ];
  const links = (h: HTMLElement) => [...h.querySelectorAll<HTMLAnchorElement>(".chip-dashboards a")];

  it("shows nothing without templates", () => {
    const { h, strip } = mount();
    strip.update(input());
    strip.update(input({ dashboards: [] }));
    expect(h.querySelector(".chip-dashboards")).toBeNull();
  });
  it("fills the room's ids, and opens each in a new tab with no referrer", () => {
    const { h, strip } = mount();
    strip.update(input({ dashboards: templates, summary: summary({ task: "3kq7x2ma" }) }));
    const chip = h.querySelector(".strip-tier2 > .fact-group[data-group=links] > .chip-dashboards")!;
    expect(chip.textContent).toBe("Dashboards: Room metrics · Run · Task");
    expect(links(h).map((a) => a.href)).toEqual([
      "https://grafana.example.com/d/agent-room/x?var-room=3kq7x2ma",
      "https://grafana.example.com/d/agent-run/x?var-run=ikely2yk",
      "https://grafana.example.com/d/agent-factory/x?var-task=3kq7x2ma"]);
    for (const a of links(h)) expect([a.rel, a.target]).toEqual(["noopener noreferrer", "_blank"]);
  });
  it("hides a {run} link with no run and a {task} link with no task", () => {
    const { h, strip } = mount();
    strip.update(input({ dashboards: templates, summary: summary({ run: null }) }));
    expect(links(h).map((a) => a.textContent)).toEqual(["Room metrics"]);
    strip.update(input({ dashboards: templates.slice(1), summary: undefined }));
    expect(h.querySelector(".chip-dashboards")).toBeNull();
  });
  it("takes the last run from the run history, else the state frame", () => {
    const { h, strip } = mount();
    strip.update(input({ dashboards: templates.slice(1, 2), summary: { ...summary({ run: null }), runs: [{ id: "aaaaaaaa", role: "implementer" }, { id: "bbbbbbbb", role: "reviewer" }] } }));
    expect(links(h)[0].href).toBe("https://grafana.example.com/d/agent-run/x?var-run=bbbbbbbb");
    strip.update(input({ dashboards: templates.slice(1, 2), summary: undefined,
      snap: { ...snap, runs: [{ id: "cccccccc", role: "implementer", phase: "Running" }] } }));
    expect(links(h)[0].href).toBe("https://grafana.example.com/d/agent-run/x?var-run=cccccccc");
  });
  // #630: a chip can open on the room's own lifetime.
  it("fills {created} and {ended} in epoch ms, {ended} now while the room runs", () => {
    const { h, strip } = mount();
    const life = [{ label: "Life", url: "https://grafana.example.com/d/x?from={created}&to={ended}" }];
    const createdAt = "2026-11-18T09:00:00Z", closedAt = "2026-11-18T10:00:00Z";
    strip.update(input({ dashboards: life, snap: { ...snap, createdAt } }));
    expect(links(h)[0].href).toBe(`https://grafana.example.com/d/x?from=${Date.parse(createdAt)}&to=now`);
    strip.update(input({ dashboards: life, snap: { ...snap, createdAt, closedAt, sealed: true } }));
    expect(links(h)[0].href).toBe(`https://grafana.example.com/d/x?from=${Date.parse(createdAt)}&to=${Date.parse(closedAt)}`);
    strip.update(input({ dashboards: life, snap: { ...snap, createdAt: undefined } }));
    expect(h.querySelector(".chip-dashboards")).toBeNull(); // a broker that does not say: hidden
  });
  it("drops a link that does not come out https", () => {
    const { h, strip } = mount();
    strip.update(input({ dashboards: [{ label: "Plain", url: "http://grafana.example.com/?r={room}" }] }));
    expect(h.querySelector(".chip-dashboards")).toBeNull();
  });
});

describe("plainText", () => {
  it.each([
    ["bold", "Waiting for you to **approve** the plan", "Waiting for you to approve the plan"],
    ["bold underscores", "this is __bold__ text", "this is bold text"],
    ["italic star", "an *important* step", "an important step"],
    ["italic underscore", "an _important_ step", "an important step"],
    ["code", "run `task check` now", "run task check now"],
    ["link", "see [the PR](https://example.com/pull/1) now", "see the PR now"],
    ["heading", "## Plan\nstep one", "Plan step one"],
    ["list markers", "- one\n* two\n1. three", "one two three"],
    ["blockquote", "> quoted line", "quoted line"],
    ["snake_case kept", "edit my_var_name and snake_case_id", "edit my_var_name and snake_case_id"],
    ["lone star kept", "compute 2 * 3 first", "compute 2 * 3 first"],
    ["whitespace collapsed", "  a \n\n  b\t c  ", "a b c"],
    ["plain unchanged", "Waiting for approval", "Waiting for approval"],
  ])("%s", (_n, src, want) => {
    expect(plainText(src)).toBe(want);
  });
});

// CD23: the strip's one dollars chip, in the room's own words: a settled figure, or the state that
// stands in its place. An absent `spend` is the unpriced case, exactly as the Go card reads it, so the
// chip does not depend on the field being there.
describe("the strip's dollars", () => {
  it("shows a final figure, and says settling or unpriced instead of a figure that may change", () => {
    const { h, strip } = mount();
    const done = (over: Partial<Summary["status"]> = {}) =>
      input({ summary: summary({ state: "done", phase: "Done", ...over }) });
    const figures = () => h.querySelector(".chip-budget .budget-figures")?.textContent;
    strip.update(done({ spend: { usedMicroUSD: 310_000, limitMicroUSD: 1_500_000 } }));
    expect(figures()).toBe("spend settling · 189 k of 1.5 M tokens");
    strip.update(done({ spend: { usedMicroUSD: 310_000, limitMicroUSD: 1_500_000 }, spendFinal: true }));
    expect(figures()).toBe("$0.31 of $1.50 · 189 k of 1.5 M tokens");
    strip.update(done({ spend: { usedMicroUSD: 0, limitMicroUSD: 1_500_000 } }));
    expect(figures()).toBe("spend unpriced · 189 k of 1.5 M tokens");
    // No `spend` at all, tokens spent: the same words the card uses, not silence.
    strip.update(done());
    expect(figures()).toBe("spend unpriced · 189 k of 1.5 M tokens");
    // A finished task that spent nothing has nothing to say.
    strip.update(done({ budget: null }));
    expect(h.querySelector(".chip-budget")).toBeNull();
  });
});

// One meter for the task's budget: the dollars and the tokens, the one nearer its limit driving
// the bar and the tone (warn from 80 %, over at 100 %).
describe("budgetMeter", () => {
  const st = (over: Partial<Summary["status"]>) => summary({ state: "running", ...over }).status;
  const tokens = (used: number, limit: number) => ({ budget: { usedTokens: used, limitTokens: limit } });
  const dollars = (used: number, limit?: number) => ({ spend: { usedMicroUSD: used, limitMicroUSD: limit } });
  it.each([
    ["tokens alone", st(tokens(189_093, 1_500_000)), { figures: ["189 k of 1.5 M tokens"], pct: 13 }],
    ["tokens at 80 %", st(tokens(800, 1000)), { figures: ["800 of 1 k tokens"], pct: 80, level: "warn" }],
    ["tokens spent", st(tokens(1000, 1000)), { figures: ["1 k of 1 k tokens"], pct: 100, level: "over" }],
    ["dollars nearer their limit", st({ ...tokens(150_000, 1_500_000), ...dollars(4_500_000, 5_000_000) }),
      { figures: ["$4.50 of $5.00", "150 k of 1.5 M tokens"], pct: 90, level: "warn" }],
    ["tokens nearer theirs", st({ ...tokens(1_200_000, 1_500_000), ...dollars(40_000, 5_100_000) }),
      { figures: ["$0.04 of $5.10", "1.2 M of 1.5 M tokens"], pct: 80, level: "warn" }],
    ["dollars spent", st({ ...tokens(10, 1000), ...dollars(5_100_000, 5_100_000) }),
      { figures: ["$5.10 of $5.10", "10 of 1 k tokens"], pct: 100, level: "over" }],
    ["dollars with no limit", st({ budget: null, ...dollars(40_000) }), { figures: ["$0.04"] }],
    ["a zero token limit", st(tokens(5000, 0)), { figures: ["5 k tokens"] }],
    ["nothing spent, nothing known", st({ budget: null }), undefined],
  ])("%s", (_, status, want) => {
    expect(budgetMeter(status)).toEqual(want);
  });
});

describe("the strip's routine deep-link", () => {
  it("links routine-triggered rooms to the routine detail or repo-filtered routines list", () => {
    const { h, strip } = mount();
    strip.update(input({ summary: summary({ repository: "Smana/maku", source: "routine", routine: "dead-links" }) }));
    const exact = h.querySelector<HTMLAnchorElement>(".chip-routine a")!;
    expect(exact).not.toBeNull();
    expect(exact.textContent).toBe("dead-links");
    expect(exact.getAttribute("href")).toBe("/routines/Smana/maku/dead-links");

    strip.update(input({ summary: summary({ repository: "Smana/maku", profile: { name: "quick", source: "schedule", cohort: "labeled" } }) }));
    const fallback = h.querySelector<HTMLAnchorElement>(".chip-routine a")!;
    expect(fallback.textContent).toBe("View routines");
    expect(fallback.getAttribute("href")).toBe("/routines?repo=Smana%2Fmaku");

    strip.update(input({ summary: summary({ repository: "Smana/maku", source: "issue" }) }));
    expect(h.querySelector(".chip-routine")).toBeNull();
  });
});

// The breadcrumb above the title: project › repository › issue, each linked where the summary
// carries the target. The project chip it replaces said the project alone.
describe("the strip's breadcrumb", () => {
  const crumbs = (h: HTMLElement) => [...h.querySelectorAll(".strip-crumbs li")].map((li) => {
    const a = li.querySelector("a");
    return [li.textContent, a?.getAttribute("href") ?? ""];
  });
  it("names the project, the repository and the issue, each a link, as text", () => {
    const { h, strip } = mount();
    strip.update(input({ summary: summary({ project: { id: "k3f7a2qz", title: "<b>SSO</b>" }, repository: "Smana/maku" }) }));
    const nav = h.querySelector<HTMLElement>("nav.strip-crumbs")!;
    expect(nav.getAttribute("aria-label")).toBe("Breadcrumb");
    expect(nav.hidden).toBe(false);
    expect(crumbs(h)).toEqual([["<b>SSO</b>", "/projects/k3f7a2qz"], ["Smana/maku", "https://github.com/Smana/maku"], ["#74", "https://github.com/o/r/issues/74"]]);
    expect(h.querySelector("b")).toBeNull();
    expect(h.querySelector(".chip-project")).toBeNull(); // the chip is gone: the trail says it
  });
  it("leaves the project out without one, and the repository unlinked off GitHub", () => {
    const { h, strip } = mount();
    strip.update(input({ summary: summary() }));
    expect(crumbs(h)).toEqual([["o/r", "https://github.com/o/r"], ["#74", "https://github.com/o/r/issues/74"]]);
    strip.update(input({ summary: summary({ repository: "acme/tool", pr: null, issue: { number: 3, url: "http://git.example/3" } }) }));
    expect(crumbs(h)).toEqual([["acme/tool", ""], ["#3", ""]]);
  });
  it("hides before the summary arrives", () => {
    const { h, strip } = mount();
    strip.update(input({ summary: undefined }));
    expect(h.querySelector<HTMLElement>("nav.strip-crumbs")!.hidden).toBe(true);
  });
});

// The Now band (DESIGN.md): what the agent says it does leads, its call the detail; a stable name
// on the jump; the merge mode and Stop beside Needs you; still when the room is quiet.
describe("the Now band", () => {
  const at = Date.parse("2026-12-18T10:00:00Z");
  const said = { seq: 8, text: "Reading the plugin **SDK** types. Then the tests.", status: "message" as const, ts: "2026-12-18T09:59:40Z", by: "implementer" };
  const call = { seq: 9, text: "terminal grep -n Plugin sdk.go", status: "running" as const, ts: "2026-12-18T09:59:48Z", by: "implementer" };
  const band = (over: Partial<StripInput>) => {
    const h = document.createElement("header");
    const strip = mountStrip(h, () => at);
    strip.update(input({ running: true, ...over }));
    return { h, strip };
  };
  it("leads with the agent's first sentence, its running call beside it in mono, the call's status and age", () => {
    const { h } = band({ now: { ...said, call } });
    expect([...h.querySelectorAll(".now-link > *")].map((e) => [e.className, e.textContent]))
      .toEqual([["now-text", "Reading the plugin SDK types."], ["now-call", "terminal grep -n Plugin sdk.go"], ["now-meta", " · running · just now"]]);
    expect(h.querySelector(".now-call")?.tagName).toBe("CODE");
  });
  it("names the jump for what it does and describes it by what it shows", () => {
    const { h, strip } = band({ now: { ...said, call } });
    const b = h.querySelector<HTMLButtonElement>(".now-link")!;
    expect(b.getAttribute("aria-label")).toBe("Jump to the latest activity");
    const described = () => h.querySelector(".now-link")!.getAttribute("aria-describedby")!.split(" ").map((id) => h.querySelector(`#${id}`)?.textContent);
    expect(described()).toEqual(["Reading the plugin SDK types.", "terminal grep -n Plugin sdk.go", " · running · just now"]);
    let jumped = 0;
    strip.onNowClick((seq) => { jumped = seq; });
    b.click();
    expect(jumped).toBe(9); // the latest activity: the call's row
    strip.update(input({ running: true, now: { ...said, text: "Found it." } }));
    expect(h.querySelector(".now-link")!.getAttribute("aria-label")).toBe("Jump to the latest activity");
    expect(described()).toEqual(["Found it.", " · just now"]);
  });
  it("drops the run chip while the status already names the persona and age", () => {
    const run = { id: "r1", role: "implementer", startedAt: "2026-12-18T09:55:00Z" };
    const { h } = band({ summary: summary({ state: "running", run }) });
    expect(h.querySelector(".run-status")?.textContent).toBe(" Running — implementer, 5 min");
    expect(h.querySelector(".chip-run")).toBeNull();
    expect(h.querySelector(".chip-run-detail")?.textContent).toBe("r1"); // the quiet row keeps the id
  });
  it("shows the merge mode in its state's colour key, with who merges in words", () => {
    const { h } = band({ summary: summary({ policy: { class: "review", mode: "unarmed", how: "" } }) });
    const c = h.querySelector<HTMLElement>(".strip-band .chip-merge")!;
    expect(c.dataset.mode).toBe("unarmed");
    expect(c.textContent).toBe("Merge review · unarmed — a maintainer merges");
    const { h: none } = band({});
    expect(none.querySelector(".chip-merge")).toBeNull();
  });
  it("offers a slot for Stop after Needs you, kept across rebuilds", () => {
    const { h, strip } = band({ needs: 1 });
    strip.stopSlot.append(document.createElement("button"));
    expect([...h.querySelector(".band-acts")!.children].map((c) => c.className)).toEqual(["needs-pill", "band-stop"]);
    strip.update(input({ running: true, needs: 2, summary: summary({ phase: "Reviewing" }) }));
    expect(h.querySelector(".band-stop button")).not.toBeNull();
  });
  it("moves only on the pulse, and says how long a quiet run has been quiet", () => {
    const { h, strip } = band({ pulse: { on: true } });
    const b = h.querySelector<HTMLElement>(".strip-band")!;
    expect(b.dataset.pulse).toBe("on");
    expect(h.querySelector(".band-quiet")?.textContent).toBe("");
    strip.update(input({ running: true, pulse: { on: false, quietMs: 7 * 60_000 } }));
    expect(b.dataset.pulse).toBe("off");
    expect(h.querySelector(".band-quiet")?.textContent).toBe("quiet for 7 min");
    expect(h.querySelector(".run-status-live")?.textContent).not.toContain("quiet"); // the twin stays still
    strip.update(input({ running: true }));
    expect(b.dataset.pulse).toBe("off");
  });
});

// No run on: what comes next leads the band (who acts, and what), the last activity a quiet line
// under it: "Last: … · 12 d ago".
describe("the Now band with no run", () => {
  it("leads with what comes next, the last activity after it", () => {
    const h = document.createElement("header");
    const strip = mountStrip(h, () => Date.parse("2026-10-04T14:00:00Z"));
    const hi = { seq: 3, text: "I approved PR #94 at head 949cef3. Merging is yours.", status: "message" as const, ts: "2026-10-04T13:59:58Z" };
    strip.update(input({ running: false, ran: true, now: hi, summary: summary({ phase: "AwaitingHuman" }) }));
    const band = h.querySelector<HTMLElement>(".strip-band")!;
    expect(band.dataset.run).toBe("off");
    expect([...band.children].map((c) => c.classList[0])).toEqual(["band-main", "strip-tail", "strip-now", "band-facts"]);
    expect(h.querySelector(".strip-now")?.textContent).toBe("Last: I approved PR #94 at head 949cef3. · just now");
    expect(h.querySelector(".now-lead")?.textContent).toBe("Last: ");
    // A run starts: the Now line goes back beside the status.
    strip.update(input({ running: true, now: hi }));
    expect(band.dataset.run).toBe("on");
    expect(h.querySelector(".band-main > .strip-now")).not.toBeNull();
  });
});

describe("firstSentence", () => {
  it.each([
    ["Reading the types. Then the tests.", "Reading the types."],
    ["Done! Next step.", "Done!"],
    ["Is it green? Checking.", "Is it green?"],
    ["no stop at all", "no stop at all"],
    ["v1.2.3 is out. Tagging.", "v1.2.3 is out."],
  ])("%s", (src, want) => expect(firstSentence(src)).toBe(want));
});
